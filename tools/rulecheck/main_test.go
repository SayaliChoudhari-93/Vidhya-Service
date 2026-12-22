package main

import (
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestDetectsViolations feeds the checker a tiny repository that breaks
// each rule once and asserts every rule fires.
func TestDetectsViolations(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/web/router.go", `package web
func NewRouter() {
	public("/v1/debug/users", handleDebug(a), http.MethodGet)
	route("/v1/schools/{school_id}/students/{student_id}", handleGetStudent(a), http.MethodGet, anyRole...)
	api.HandleFunc("/v1/sneaky", handleDebug(a))
	x := RequireRoles()
}
`)
	write(t, root, "src/web/handlers_student.go", `package web
func handleGetStudent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := mux.Vars(r)["student_id"]
		a.DB.Raw("select * from students where id = '" + id + "'")
		logger.Infof("login for %s with %s", email, password)
	}
}
func handleDebug(a *app.App) http.HandlerFunc { return nil }
`)
	write(t, root, "src/model/user.go", `package model
type User struct {
	PasswordHash string `+"`json:\"passwordHash\"`"+`
}
`)
	write(t, root, "src/util/tls.go", `package util
import "math/rand"
var c = tls.Config{InsecureSkipVerify: true}
`)
	write(t, root, "src/services/class/divisions.go", `package class
import "vidhya-service/src/services/sensitive"
func sortByCategory(a *app.App) { a.SensitiveService.Get(ctx, "", "") }
func init() { util.UseFastPasswordHashingForTests() }
`)
	write(t, root, "src/web/waived.go", `package web
func f() { db.Where(fmt.Sprintf("x = %d", 1)) } // rulecheck:allow SQL-01 constant format, no user input
`)

	c := &checker{root: root, fset: token.NewFileSet(), lines: map[string][]string{}}
	c.checkRouter()
	for _, f := range c.goFiles() {
		c.checkGoFile(f)
	}
	c.checkHandlersScoping()

	got := map[string]int{}
	for _, f := range c.findings {
		got[f.Rule]++
		if strings.HasSuffix(f.File, "waived.go") {
			t.Errorf("waiver ignored: %s", f)
		}
	}
	for _, rule := range []string{"SEC-01", "SEC-02", "TEN-01", "TEN-02", "SQL-01", "LOG-01", "LAY-01", "DATA-01", "DATA-10", "SEC-05", "SEC-06", "SEC-11"} {
		if got[rule] == 0 {
			t.Errorf("rule %s did not fire; findings: %v", rule, c.findings)
		}
	}
}

// TestCurrentTreeIsClean keeps the real repository compliant.
func TestCurrentTreeIsClean(t *testing.T) {
	c := &checker{root: "../..", fset: token.NewFileSet(), lines: map[string][]string{}}
	c.checkRouter()
	for _, f := range c.goFiles() {
		c.checkGoFile(f)
	}
	c.checkHandlersScoping()
	c.checkMigrationRollbacks()
	for _, f := range c.findings {
		t.Error(f)
	}
}

// authRoute (route + strict rate limit) must also declare roles, and is
// otherwise accepted.
func TestAuthRouteNeedsRoles(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/web/router.go", `package web
func NewRouter() {
	authRoute := func(path string, handler http.Handler, method string, roles ...model.Role) {
		api.Handle(path, Chain(handler, authLimiter, authed, RequireRoles(roles...))).Methods(method)
	}
	authRoute("/v1/auth/ok", handleOK(a), http.MethodPost, anyRole...)
	authRoute("/v1/auth/norole", handleOK(a), http.MethodPost)
}
`)
	c := &checker{root: root, fset: token.NewFileSet(), lines: map[string][]string{}}
	c.checkRouter()
	var sec01, sec02 int
	for _, f := range c.findings {
		switch f.Rule {
		case "SEC-01":
			sec01++
		case "SEC-02":
			sec02++
			if !strings.Contains(f.Msg, "/v1/auth/norole") {
				t.Errorf("unexpected finding: %s", f)
			}
		}
	}
	if sec01 != 0 || sec02 != 1 {
		t.Errorf("want 0 SEC-01 and 1 SEC-02, got %d and %d: %v", sec01, sec02, c.findings)
	}
}

func TestChangesetWithoutRollbackIsFlagged(t *testing.T) {
	root := t.TempDir()
	write(t, root, "sql/changelogs/019-old.sql", "--liquibase formatted sql\n--changeset v:019a\nCREATE TABLE a (id INT);\n")
	write(t, root, "sql/changelogs/020-new.sql", `--liquibase formatted sql
--changeset v:020a
ALTER TABLE a ADD COLUMN b INT;
--rollback ALTER TABLE a DROP COLUMN b;

--changeset v:020b
ALTER TABLE a ADD COLUMN c INT;
`)
	c := &checker{root: root, fset: token.NewFileSet(), lines: map[string][]string{}}
	c.checkMigrationRollbacks()
	if len(c.findings) != 1 || c.findings[0].Rule != "DB-03" || !strings.Contains(c.findings[0].Msg, "v:020b") {
		t.Fatalf("want one DB-03 finding for v:020b, got %v", c.findings)
	}
}
