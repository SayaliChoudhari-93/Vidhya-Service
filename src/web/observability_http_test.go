package web

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProbes(t *testing.T) {
	e := newTestEnv(t, nil)
	require.Equal(t, 200, e.req("GET", "/livez", "", nil).Code)
	require.Equal(t, 200, e.req("GET", "/readyz", "", nil).Code)

	// With the database gone, readiness fails and liveness does not.
	sqlDB, err := e.a.DB.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
	r := e.req("GET", "/readyz", "", nil)
	require.Equal(t, 503, r.Code)
	require.Contains(t, r.Body.String(), "DOWN")
	require.Equal(t, 200, e.req("GET", "/livez", "", nil).Code)
}

func TestPrometheusMetrics(t *testing.T) {
	e := newTestEnv(t, map[string]string{"METRICS_TOKEN": "scrape-token-0123456789"})
	w := e.seedSchool("PRM")
	e.must(200, "GET", "/v1/schools/"+w.SchoolID+"/students/"+w.Student1, w.PrincipalTok, nil)

	// Still guarded like the JSON form.
	require.Equal(t, 401, e.req("GET", "/metrics?format=prometheus", "", nil).Code)
	require.Equal(t, 403, e.req("GET", "/metrics?format=prometheus", w.PrincipalTok, nil).Code)

	r := e.req("GET", "/metrics?format=prometheus", "scrape-token-0123456789", nil)
	require.Equal(t, 200, r.Code)
	require.True(t, strings.HasPrefix(r.Header().Get("Content-Type"), "text/plain"))
	body := r.Body.String()
	require.Contains(t, body, `/v1/schools/{school_id}/students/{student_id}"`)
	require.Contains(t, body, "vidhya_db_open_connections")
	require.Contains(t, body, "vidhya_outbox_pending")
	// Labels hold route templates, never IDs (cardinality and privacy).
	require.NotContains(t, body, w.SchoolID)
	require.NotContains(t, body, w.Student1)

	// The JSON form is unchanged for existing callers.
	r = e.req("GET", "/metrics", "scrape-token-0123456789", nil)
	require.Contains(t, r.Body.String(), "requestsTotal")
}
