package web

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestPostmanCollectionRunsAgainstTheAPI sends every generated request, in
// the collection's order, to the real handlers, as Postman's Collection
// Runner would. It plays the collection's scripts in Go: the fresh values of
// the pre-request script, and the saved IDs and tokens of each request's
// test script. Each request must get its expected status, and none a 5xx.
// So the file a user imports is known to work.
func TestPostmanCollectionRunsAgainstTheAPI(t *testing.T) {
	e := newTestEnv(t, nil)
	reqs := generatePostmanRequests(t)
	vars := map[string]string{}
	for _, v := range pmVariables() {
		vars[v[0]] = v[1]
	}
	vars["adminEmail"], vars["adminPassword"] = adminEmail, testPass
	rng := rand.New(rand.NewSource(1))
	var failures []string
	for i, r := range reqs {
		n := fmt.Sprintf("%08d%02d", time.Now().UnixNano()%1e8, rng.Intn(90)+10)
		vars["rand_email"] = "pm" + n + "@vidhya.test"
		vars["rand_phone"] = "+919" + n[len(n)-9:]
		vars["rand_code"] = "PM" + n[len(n)-6:]
		vars["rand_num"] = "PM-" + n
		vars["run"] = n
		vars["rand_roll"] = strconv.Itoa(rng.Intn(999) + 1)
		for k := 1; k <= 9; k++ {
			m := n[:len(n)-1] + strconv.Itoa(k)
			vars["rand_email_"+strconv.Itoa(k)] = "pm" + m + "@vidhya.test"
			vars["rand_phone_"+strconv.Itoa(k)] = "+919" + m[len(m)-9:]
			vars["rand_code_"+strconv.Itoa(k)] = "PM" + m[len(m)-6:]
			vars["rand_num_"+strconv.Itoa(k)] = "PM-" + m
		}
		now := time.Now()
		vars["today"] = now.Format("2006-01-02")
		vars["now"] = now.UTC().Format("2006-01-02T15:04:05Z")
		vars["next_week"] = now.AddDate(0, 0, 7).Format("2006-01-02")
		vars["next_month"] = now.AddDate(0, 0, 30).Format("2006-01-02")
		vars["this_month"] = now.Format("2006-01")
		soon := now.Add(72 * time.Hour).UTC().Truncate(time.Minute)
		vars["soon"], vars["soon_end"] = soon.Format(time.RFC3339), soon.Add(time.Hour).Format(time.RFC3339)

		path := fill(r.Path, vars)
		var on []string
		for _, q := range r.Query {
			if q[1] != "" {
				on = append(on, q[0]+"="+fill(q[1], vars))
			}
		}
		if len(on) > 0 {
			path += "?" + strings.Join(on, "&")
		}
		tok := vars["accessToken"]
		switch r.Token {
		case "-":
			tok = ""
		case "":
		default:
			tok = vars[r.Token]
		}
		var body interface{}
		if r.Body != "" {
			body = fill(r.Body, vars)
		}
		ct := r.ContentType
		if ct == "" {
			ct = "application/json"
		}
		res := e.req(r.Method, path, tok, body, "Content-Type", ct)
		ok := false
		for _, c := range r.Expect {
			ok = ok || res.Code == c
		}
		if os.Getenv("PM_DEBUG") != "" {
			saved := []string{}
			for k := range r.Saves {
				saved = append(saved, k+"="+vars[k])
			}
			b := res.Body.String()
			if len(b) > 140 {
				b = b[:140]
			}
			t.Logf("%3d %d %-6s %-70s saves%v %s", i, res.Code, r.Method, r.Path, saved, b)
		}
		if res.Code >= 500 || !ok {
			msg := res.Body.String()
			if len(msg) > 220 {
				msg = msg[:220]
			}
			failures = append(failures, fmt.Sprintf("%3d %-52s %s %s -> %d (want %v) %s", i, r.Folder+" / "+r.Name, r.Method, r.Path, res.Code, r.Expect, msg))
		}
		if res.Code < 300 {
			var j interface{}
			_ = json.Unmarshal(res.Body.Bytes(), &j)
			for k, expr := range r.Saves {
				if v := evalSave(t, expr, j); v != "" {
					vars[k] = v
				}
			}
			if len(r.SaveFromBody) > 0 {
				var b map[string]interface{}
				_ = json.Unmarshal([]byte(fill(r.Body, vars)), &b)
				for k, f := range r.SaveFromBody {
					if s, ok := b[f].(string); ok {
						vars[k] = s
					}
				}
			}
		}
		// The test platform admin must use two-factor sign-in, so Login only
		// gives a set-up token. Postman users enrol or run locally with
		// APP_MFA_REQUIRED_ROLES=none; here a full token is minted instead.
		if r.Key == "" && r.Name == "Two-factor code (if asked)" {
			vars["accessToken"] = e.tokenFor(e.adminID)
		}
	}
	require.Empty(t, failures, "requests that did not get their expected status:\n%s", strings.Join(failures, "\n"))
}

var pmVarRef = regexp.MustCompile(`\{\{([A-Za-z_$][A-Za-z0-9_]*)\}\}`)

func fill(s string, vars map[string]string) string {
	return pmVarRef.ReplaceAllStringFunc(s, func(m string) string {
		k := m[2 : len(m)-2]
		if v, ok := vars[k]; ok && v != "" {
			return v
		}
		return "unset-" + k
	})
}

// evalSave evaluates the small JS expressions the save scripts use:
// alternatives joined by "||", each a path like j.a.b or j.list[0].id, or
// "(j.a && j.a.b)".
func evalSave(t *testing.T, expr string, j interface{}) string {
	for _, alt := range strings.Split(expr, "||") {
		alt = strings.TrimSpace(alt)
		if strings.HasPrefix(alt, "(") {
			parts := strings.Split(strings.Trim(alt, "()"), "&&")
			alt = strings.TrimSpace(parts[len(parts)-1])
		}
		require.True(t, strings.HasPrefix(alt, "j"), "save expression %q", expr)
		cur := j
		for _, seg := range strings.Split(strings.TrimPrefix(strings.TrimPrefix(alt, "j"), "."), ".") {
			if seg == "" {
				continue
			}
			name, idx := seg, -1
			if k := strings.Index(seg, "["); k >= 0 {
				name = seg[:k]
				idx, _ = strconv.Atoi(strings.Trim(seg[k:], "[]"))
			}
			if name != "" {
				m, _ := cur.(map[string]interface{})
				cur = m[name]
			}
			if idx >= 0 {
				a, _ := cur.([]interface{})
				if idx < len(a) {
					cur = a[idx]
				} else {
					cur = nil
				}
			}
		}
		if s, ok := cur.(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func TestPostmanDump(t *testing.T) {
	if os.Getenv("PM_DUMP") == "" {
		t.Skip()
	}
	for i, r := range generatePostmanRequests(t) {
		if os.Getenv("PM_DUMP") == "all" || r.Folder == pmSetup {
			t.Logf("%3d [%s] %s %s\n%s", i, r.Folder, r.Method, r.Path, strings.ReplaceAll(r.Body, "\n", " "))
		}
	}
}
