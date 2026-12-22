package web

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The Postman collection (docs/postman) is a supporting file people use by
// hand. This test keeps it honest: every request in it must call a route
// that exists, with a method that route accepts, so the collection can
// never drift from the code. Requests under "Negative checks" must also
// carry a Postman test that asserts the refusal, and accept no 2xx.
// postman_gen_test.go generates the file and checks every route is in it;
// postman_run_test.go runs it against the API.

type postmanItem struct {
	Name    string        `json:"name"`
	Item    []postmanItem `json:"item"`
	Request *struct {
		Method string          `json:"method"`
		URL    json.RawMessage `json:"url"`
	} `json:"request"`
	Event []struct {
		Script struct {
			Exec []string `json:"exec"`
		} `json:"script"`
	} `json:"event"`
}

var (
	postmanVar    = regexp.MustCompile(`\{\{[a-zA-Z0-9_]+\}\}`)
	postmanExpect = regexp.MustCompile(`to\.be\.oneOf\(\[([0-9, ]+)\]\)`)
)

func TestPostmanCollectionMatchesRoutes(t *testing.T) {
	raw, err := os.ReadFile("../../docs/postman/vidhya-service.postman_collection.json")
	require.NoError(t, err)
	var c struct {
		Item []postmanItem `json:"item"`
	}
	require.NoError(t, json.Unmarshal(raw, &c))

	e := newTestEnv(t, nil)
	known := map[string]bool{}
	for _, r := range listRoutes(t, e.h) {
		known[r.Method+" "+pathVar.ReplaceAllString(r.Path, "{}")] = true
	}

	n, neg := 0, 0
	var walk func(items []postmanItem, folder string)
	walk = func(items []postmanItem, folder string) {
		for _, it := range items {
			if it.Request == nil {
				walk(it.Item, it.Name)
				continue
			}
			var url string
			if err := json.Unmarshal(it.Request.URL, &url); err != nil {
				var obj struct {
					Raw string `json:"raw"`
				}
				require.NoError(t, json.Unmarshal(it.Request.URL, &obj), it.Name)
				url = obj.Raw
			}
			path := strings.TrimPrefix(url, "{{baseUrl}}")
			path, _, _ = strings.Cut(path, "?")
			path = postmanVar.ReplaceAllString(path, "{}")
			key := it.Request.Method + " " + path
			require.True(t, known[key], "Postman request %q (%s) calls %s, which is not a route", it.Name, folder, key)
			if strings.Contains(folder, "Negative checks") {
				script := ""
				for _, ev := range it.Event {
					script += strings.Join(ev.Script.Exec, "\n")
				}
				m := postmanExpect.FindStringSubmatch(script)
				require.NotNil(t, m, "negative check %q must assert the refusal", it.Name)
				require.NotRegexp(t, `\b2\d\d\b`, m[1], "negative check %q must not accept success", it.Name)
				neg++
			}
			n++
		}
	}
	walk(c.Item, "")
	require.Greater(t, n, 200)
	require.GreaterOrEqual(t, neg, 9)
}
