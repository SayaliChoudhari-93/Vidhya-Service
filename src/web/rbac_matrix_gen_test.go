package web

import (
	"fmt"
	"os"
	"sort"
	"testing"
)

func TestGenRBACMatrix(t *testing.T) {
	if os.Getenv("GEN") == "" {
		t.Skip()
	}
	m := observedRBAC(t)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("\t%q: %q,\n", k, m[k])
	}
}
