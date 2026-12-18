package metrics

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestPrometheusOutput(t *testing.T) {
	c := New()
	c.Observe("GET", "/v1/schools/{school_id}/students", 200, 20*time.Millisecond)
	c.Observe("GET", "/v1/schools/{school_id}/students", 200, 300*time.Millisecond)
	c.Observe("GET", "/v1/schools/{school_id}/students", 404, 7*time.Second)
	c.Observe("POST", "/v1/auth/login", 401, time.Millisecond)

	var b bytes.Buffer
	c.WritePrometheus(&b, Gauge{Name: "vidhya_outbox_pending", Help: "x", Value: 3})
	out := b.String()
	const r = `method="GET",route="/v1/schools/{school_id}/students"`
	for _, want := range []string{
		`vidhya_http_requests_total{` + r + `,code="2xx"} 2`,
		`vidhya_http_requests_total{` + r + `,code="4xx"} 1`,
		`vidhya_http_requests_total{method="POST",route="/v1/auth/login",code="4xx"} 1`,
		// cumulative buckets: 20ms <= 0.025, 300ms <= 0.5, 7s only in +Inf
		`vidhya_http_request_duration_seconds_bucket{` + r + `,le="0.025"} 1`,
		`vidhya_http_request_duration_seconds_bucket{` + r + `,le="0.5"} 2`,
		`vidhya_http_request_duration_seconds_bucket{` + r + `,le="5"} 2`,
		`vidhya_http_request_duration_seconds_bucket{` + r + `,le="+Inf"} 3`,
		`vidhya_http_request_duration_seconds_count{` + r + `} 3`,
		"# TYPE vidhya_logins_total counter",
		"# TYPE vidhya_outbox_pending gauge\nvidhya_outbox_pending 3",
		"vidhya_http_requests_in_flight 0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// Every non-comment line is "name{labels} value" or "name value".
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.HasPrefix(l, "#") {
			continue
		}
		if f := strings.Fields(l); len(f) != 2 || !strings.HasPrefix(f[0], "vidhya_") {
			t.Errorf("malformed line %q", l)
		}
	}
}
