package web

import (
	"net/http"

	"vidhya-service/src/platform/metrics"
	"vidhya-service/src/util"
)

func handleMetrics() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		util.WriteOK(w, metrics.Global().Snapshot())
	}
}
