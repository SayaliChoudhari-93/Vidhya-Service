// Command rulecheck enforces the machine-checkable rules in
// docs/engineering/RULES.md. It runs locally (`make rulecheck`) and in CI on
// every push and pull request; any violation fails the build.
//
// Usage:
//
//	go run ./tools/rulecheck              # check the working tree
//	go run ./tools/rulecheck -base origin/main   # also check rules that need a diff
//
// A finding can be waived on a single line with a trailing
// `// rulecheck:allow <RULE-ID> <reason>` comment. Waivers are visible in
// code review and must be justified.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Finding is one rule violation.
type Finding struct {
	Rule string
	File string
	Line int
	Msg  string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: [%s] %s", f.File, f.Line, f.Rule, f.Msg)
}

// publicRoutes is the reviewed allow-list of unauthenticated endpoints
// (rule SEC-01). Adding to it requires a security review.
var publicRoutes = map[string]bool{
	"/health":                         true,
	"/livez":                          true,
	"/readyz":                         true,
	"/version":                        true,
	"/v1/auth/login":                  true,
	"/v1/auth/mfa/verify":             true,
	"/v1/auth/refresh":                true,
	"/v1/auth/password-reset/request": true,
	"/v1/auth/password-reset/confirm": true,
	// A signed, expiring play link for one user and one video; the right
	// to watch is re-checked on every request (services/learning).
	"/v1/media/videos/{token}": true,
}

type checker struct {
	root     string
	fset     *token.FileSet
	findings []Finding
	lines    map[string][]string
}

func main() {
	root := flag.String("root", ".", "repository root")
	base := flag.String("base", "", "git ref to diff against for change-based rules (e.g. origin/main)")
	flag.Parse()

	c := &checker{root: *root, fset: token.NewFileSet(), lines: map[string][]string{}}
	files := c.goFiles()

	c.checkRouter()
	for _, f := range files {
		c.checkGoFile(f)
	}
	c.checkHandlersScoping()
	c.checkSecrets()
	c.checkMigrationRollbacks()
	if *base != "" {
		c.checkMigrationsImmutable(*base)
	}

	sort.Slice(c.findings, func(i, j int) bool {
		if c.findings[i].File != c.findings[j].File {
			return c.findings[i].File < c.findings[j].File
		}
		return c.findings[i].Line < c.findings[j].Line
	})
	for _, f := range c.findings {
		fmt.Println(f)
	}
	if len(c.findings) > 0 {
		fmt.Printf("\nrulecheck: %d violation(s). See docs/engineering/RULES.md.\n", len(c.findings))
		os.Exit(1)
	}
	fmt.Println("rulecheck: OK")
}

func (c *checker) rel(p string) string {
	r, err := filepath.Rel(c.root, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}

func (c *checker) fileLines(path string) []string {
	if l, ok := c.lines[path]; ok {
		return l
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	l := strings.Split(string(b), "\n")
	c.lines[path] = l
	return l
}

// waived reports whether the line carries `rulecheck:allow <rule>`.
func (c *checker) waived(path string, line int, rule string) bool {
	l := c.fileLines(path)
	if line < 1 || line > len(l) {
		return false
	}
	return strings.Contains(l[line-1], "rulecheck:allow "+rule)
}

func (c *checker) report(rule, path string, line int, format string, args ...interface{}) {
	if c.waived(path, line, rule) {
		return
	}
	c.findings = append(c.findings, Finding{Rule: rule, File: c.rel(path), Line: line, Msg: fmt.Sprintf(format, args...)})
}

func (c *checker) goFiles() []string {
	var out []string
	_ = filepath.WalkDir(filepath.Join(c.root, "src"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".go") {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// ---------------------------------------------------------------- SEC-01 --
// Every route is authenticated and role-gated except the public allow-list.

var (
	reRouteCall = regexp.MustCompile(`^\s*(public|publicAuth|route|authRoute|bulkRoute|uploadRoute)\("([^"]+)",\s*(\w+)\(`)
	reRawHandle = regexp.MustCompile(`\b(api|router)\.(Handle|HandleFunc)\(`)
)

type routeDef struct {
	kind, path, handler string
	line                int
}

func (c *checker) routes() []routeDef {
	path := filepath.Join(c.root, "src/web/router.go")
	var out []routeDef
	for i, l := range c.fileLines(path) {
		if m := reRouteCall.FindStringSubmatch(l); m != nil {
			out = append(out, routeDef{kind: m[1], path: m[2], handler: m[3], line: i + 1})
		}
	}
	return out
}

func (c *checker) checkRouter() {
	path := filepath.Join(c.root, "src/web/router.go")
	lines := c.fileLines(path)
	if lines == nil {
		c.report("SEC-01", path, 1, "src/web/router.go not found")
		return
	}
	for i, l := range lines {
		trim := strings.TrimSpace(l)
		if strings.HasPrefix(trim, "//") {
			continue
		}
		// Raw Handle calls are only allowed inside the helper closures and for /metrics.
		if reRawHandle.MatchString(l) && !strings.Contains(l, "Chain(handler, authed") &&
			!strings.Contains(l, "Chain(handler, authLimiter, authed") &&
			!strings.Contains(l, "authLimiter(h)") && !strings.Contains(l, "api.Handle(path, h)") &&
			!strings.Contains(l, `"/metrics"`) {
			c.report("SEC-01", path, i+1, "register routes via route()/bulkRoute() so authentication and RBAC are always applied")
		}
		if strings.Contains(l, "RequireRoles()") {
			c.report("SEC-02", path, i+1, "RequireRoles must list at least one role")
		}
	}
	for _, r := range c.routes() {
		isPublic := r.kind == "public" || r.kind == "publicAuth"
		if isPublic && !publicRoutes[r.path] {
			c.report("SEC-01", path, r.line, "%s is registered without authentication but is not on the reviewed public allow-list", r.path)
		}
		if r.kind == "route" || r.kind == "authRoute" || r.kind == "bulkRoute" || r.kind == "uploadRoute" {
			if !strings.Contains(lines[r.line-1], "...)") && !strings.Contains(lines[r.line-1], "model.Role") {
				c.report("SEC-02", path, r.line, "route %s must declare an explicit role list", r.path)
			}
		}
	}
}

// ------------------------------------------------------------- TEN-01/02 --
// Handlers under /v1/schools/{school_id} must resolve the school from the
// caller's token and prove every other path/body ID belongs to that school.

var reParam = regexp.MustCompile(`\{(\w+)\}`)

func (c *checker) checkHandlersScoping() {
	bodies := map[string]string{} // handler name -> source
	pos := map[string]token.Position{}
	files, _ := filepath.Glob(filepath.Join(c.root, "src/web/handlers_*.go"))
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		af, err := parser.ParseFile(c.fset, f, src, 0)
		if err != nil {
			continue
		}
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			bodies[fd.Name.Name] = string(src[c.fset.Position(fd.Body.Pos()).Offset:c.fset.Position(fd.Body.End()).Offset])
			pos[fd.Name.Name] = c.fset.Position(fd.Pos())
		}
	}
	scoped := []string{"resolveSchoolID(", "studentScope(", "targetUser("}
	idGuards := []string{"own(", "studentScope(", "targetUser(", "requireTeachesClass(", "requireTeachesExam(", "requireClassVisible(", "BelongsToSchool("}
	for _, r := range c.routes() {
		if !strings.HasPrefix(r.path, "/v1/schools/{school_id}") {
			continue
		}
		body, ok := bodies[r.handler]
		if !ok {
			continue
		}
		p := pos[r.handler]
		if !containsAny(body, scoped) {
			c.report("TEN-01", p.Filename, p.Line, "%s (%s) must call resolveSchoolID(r) instead of trusting the path school_id", r.handler, r.path)
		}
		var others []string
		for _, m := range reParam.FindAllStringSubmatch(r.path, -1) {
			if m[1] != "school_id" {
				others = append(others, m[1])
			}
		}
		// Accepted alternative: the ID is handed to a school-scoped service
		// method together with the resolved schoolID, e.g.
		// Service.DeleteClass(ctx, schoolID, mux.Vars(r)["class_id"]).
		var unguarded []string
		for _, o := range others {
			if !strings.Contains(body, `schoolID, mux.Vars(r)["`+o+`"]`) {
				unguarded = append(unguarded, o)
			}
		}
		others = unguarded
		if len(others) > 0 && !containsAny(body, idGuards) {
			c.report("TEN-02", p.Filename, p.Line, "%s (%s) must prove %v belong to the school (own(...) / studentScope)", r.handler, r.path, others)
		}
	}
}

func containsAny(s string, subs []string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

// ------------------------------------------------- SQL-01, LOG-01, ... --

var (
	sqlMethods    = map[string]bool{"Raw": true, "Exec": true, "Where": true, "Or": true, "Not": true, "Having": true, "Joins": true, "Order": true, "Group": true}
	sensitiveName = regexp.MustCompile(`(?i)(password|passwd|secret|otp|totp|mfacode|refreshtoken|accesstoken|resettoken|plaintoken|apikey)`)
	logFuncs      = map[string]bool{"Printf": true, "Println": true, "Print": true, "Info": true, "Infof": true, "Error": true, "Errorf": true, "Warn": true, "Warnf": true, "Debug": true, "Debugf": true, "Fatal": true, "Fatalf": true}
	sensitiveTag  = regexp.MustCompile(`(?i)^(PasswordHash|MFASecret|MFAPendingSecret|TokenHash|Secret|Password)$`)
)

// sensitiveReaders may use the sensitive-profile service (DATA-10).
var sensitiveReaders = map[string]bool{
	"src/app/app.go":                 true,
	"src/web/handlers_sensitive.go":  true,
	"src/web/handlers_compliance.go": true,
}

func (c *checker) checkGoFile(path string) {
	isTest := strings.HasSuffix(path, "_test.go")
	src, err := os.ReadFile(path)
	if err != nil {
		return
	}
	af, err := parser.ParseFile(c.fset, path, src, parser.ParseComments)
	if err != nil {
		c.report("BLD-01", path, 1, "does not parse: %v", err)
		return
	}
	rel := c.rel(path)
	inWeb := strings.HasPrefix(rel, "src/web/")

	ast.Inspect(af, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			line := c.fset.Position(x.Pos()).Line
			// SQL-01: no string-built SQL.
			if sqlMethods[sel.Sel.Name] && len(x.Args) > 0 && !isTest && isDynamicString(x.Args[0]) {
				c.report("SQL-01", path, line, "%s() built from string concatenation/fmt.Sprintf - use ? placeholders", sel.Sel.Name)
			}
			// LOG-01: never log secrets.
			if logFuncs[sel.Sel.Name] && !isTest {
				if pkg, ok := sel.X.(*ast.Ident); ok && (pkg.Name == "log" || pkg.Name == "logger" || pkg.Name == "fmt" && strings.HasPrefix(sel.Sel.Name, "Print")) {
					for _, a := range x.Args[min(1, len(x.Args)):] {
						if name := identName(a); name != "" && sensitiveName.MatchString(name) {
							c.report("LOG-01", path, line, "do not log %q (credentials/secrets must never reach logs)", name)
						}
					}
				}
			}
			// LAY-01: handlers do not talk to the database directly.
			if inWeb && !isTest && (sel.Sel.Name == "Raw" || sel.Sel.Name == "Exec" || sel.Sel.Name == "Find" || sel.Sel.Name == "Create" && isDBExpr(sel.X)) && isDBExpr(sel.X) {
				c.report("LAY-01", path, line, "handlers must go through services/repositories, not gorm directly")
			}
		case *ast.KeyValueExpr:
			if id, ok := x.Key.(*ast.Ident); ok && id.Name == "InsecureSkipVerify" {
				if v, ok := x.Value.(*ast.Ident); ok && v.Name == "true" {
					c.report("SEC-05", path, c.fset.Position(x.Pos()).Line, "TLS verification must not be disabled")
				}
			}
		case *ast.StructType:
			if !strings.HasPrefix(rel, "src/model/") {
				return true
			}
			for _, f := range x.Fields.List {
				if f.Tag == nil {
					continue
				}
				tag, _ := strconv.Unquote(f.Tag.Value)
				for _, nm := range f.Names {
					if sensitiveTag.MatchString(nm.Name) && !strings.Contains(tag, `json:"-"`) {
						c.report("DATA-01", path, c.fset.Position(nm.Pos()).Line, "field %s must be tagged json:\"-\" so it is never serialised", nm.Name)
					}
				}
			}
		case *ast.SelectorExpr:
			// SEC-11: weak password hashing is for test binaries only.
			if !isTest && x.Sel.Name == "UseFastPasswordHashingForTests" {
				c.report("SEC-11", path, c.fset.Position(x.Pos()).Line, "UseFastPasswordHashingForTests may be called only from _test.go files")
			}
			// DATA-10: a student's category, Aadhaar or health details never
			// drive anything else (division allotment, sorting, fees): only
			// the sensitive-profile and data-export handlers read them.
			if !isTest && (x.Sel.Name == "SensitiveService" || x.Sel.Name == "NewSensitiveRepository") && !sensitiveReaders[rel] {
				c.report("DATA-10", path, c.fset.Position(x.Pos()).Line,
					"%s is used only by the sensitive-profile and export handlers; category and health data must not drive other features", x.Sel.Name)
			}
		case *ast.ImportSpec:
			if x.Path.Value == `"vidhya-service/src/services/sensitive"` && !isTest && !sensitiveReaders[rel] {
				c.report("DATA-10", path, c.fset.Position(x.Pos()).Line,
					"only the sensitive-profile and export handlers may import services/sensitive")
			}
			if x.Path.Value == `"math/rand"` && !isTest && (strings.Contains(rel, "util/") || strings.Contains(rel, "services/auth")) {
				c.report("SEC-06", path, c.fset.Position(x.Pos()).Line, "use crypto/rand for anything security related")
			}
		}
		return true
	})
}

func isDBExpr(e ast.Expr) bool {
	s, ok := e.(*ast.SelectorExpr)
	return ok && s.Sel.Name == "DB"
}

func identName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	}
	return ""
}

// isDynamicString is true for "a" + x or fmt.Sprintf(...) expressions.
func isDynamicString(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return false
		}
		_, l := x.X.(*ast.BasicLit)
		_, r := x.Y.(*ast.BasicLit)
		return !(l && r)
	case *ast.CallExpr:
		if s, ok := x.Fun.(*ast.SelectorExpr); ok {
			if p, ok := s.X.(*ast.Ident); ok && p.Name == "fmt" && strings.HasPrefix(s.Sel.Name, "Sprint") {
				return true
			}
		}
	}
	return false
}

// ---------------------------------------------------------------- SEC-04 --
// No credentials committed to the repository.

var secretPatterns = []struct {
	re   *regexp.Regexp
	what string
}{
	{regexp.MustCompile(`-----BEGIN (RSA |EC |OPENSSH |DSA )?PRIVATE KEY-----`), "private key"},
	{regexp.MustCompile(`AKIA[0-9A-Z]{16}`), "AWS access key id"},
	{regexp.MustCompile(`(?i)aws_secret_access_key\s*[=:]\s*[A-Za-z0-9/+=]{30,}`), "AWS secret key"},
	{regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{36,}`), "GitHub token"},
	{regexp.MustCompile(`sk-ant-[A-Za-z0-9\-_]{20,}`), "Anthropic API key"},
	{regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`), "Slack token"},
	{regexp.MustCompile(`(?i)(postgres|mysql)://[^:\s/]+:[^@\s$]{4,}@[^\s]+`), "database URL with password"},
}

func (c *checker) checkSecrets() {
	out, err := exec.Command("git", "-C", c.root, "ls-files").Output()
	if err != nil {
		return
	}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		f := sc.Text()
		base := filepath.Base(f)
		if base == ".env" || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || base == "credentials.json" {
			c.report("SEC-04", filepath.Join(c.root, f), 1, "secret-bearing file must not be committed")
			continue
		}
		if strings.HasPrefix(f, "tools/rulecheck/") || strings.HasSuffix(f, ".sum") {
			continue
		}
		full := filepath.Join(c.root, f)
		for i, l := range c.fileLines(full) {
			for _, p := range secretPatterns {
				if p.re.MatchString(l) {
					c.report("SEC-04", full, i+1, "possible %s committed", p.what)
				}
			}
		}
	}
}

// ---------------------------------------------------------------- DB-01 --
// Applied Liquibase changelogs are immutable: add a new file instead.

func (c *checker) checkMigrationsImmutable(base string) {
	out, err := exec.Command("git", "-C", c.root, "diff", "--name-status", base+"...HEAD", "--", "sql/changelogs").Output()
	if err != nil {
		c.report("DB-01", filepath.Join(c.root, "sql/changelogs"), 1, "cannot diff against %s: %v", base, err)
		return
	}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(l)
		if len(fields) < 2 {
			continue
		}
		st := fields[0]
		if strings.HasPrefix(st, "M") || strings.HasPrefix(st, "D") || strings.HasPrefix(st, "R") {
			c.report("DB-01", filepath.Join(c.root, fields[1]), 1, "existing changelog %s was %s; changelogs are append-only - add a new numbered file", fields[1], map[byte]string{'M': "modified", 'D': "deleted", 'R': "renamed"}[st[0]])
		}
	}
}

// ---------------------------------------------------------------- DB-03 --
// Every changeset from 020 on carries a --rollback, so a bad release can be
// undone with "liquibase rollback-count". 001-019 predate the rule and,
// being immutable (DB-01), are restored from a point-in-time backup instead.

// firstChangelogNeedingRollback is the first numbered file DB-03 covers.
const firstChangelogNeedingRollback = 20

func (c *checker) checkMigrationRollbacks() {
	files, _ := filepath.Glob(filepath.Join(c.root, "sql/changelogs/*.sql"))
	for _, f := range files {
		var num int
		if _, err := fmt.Sscanf(filepath.Base(f), "%d-", &num); err != nil || num < firstChangelogNeedingRollback {
			continue
		}
		name, start, hasRollback := "", 0, false
		flush := func() {
			if name != "" && !hasRollback {
				c.report("DB-03", f, start, "changeset %s has no --rollback; every changeset from %03d on must be reversible", name, firstChangelogNeedingRollback)
			}
		}
		for i, l := range c.fileLines(f) {
			t := strings.TrimSpace(l)
			if rest, ok := strings.CutPrefix(t, "--changeset "); ok {
				flush()
				name, start, hasRollback = strings.Fields(rest)[0], i+1, false
			} else if strings.HasPrefix(t, "--rollback ") {
				hasRollback = true
			}
		}
		flush()
	}
}
