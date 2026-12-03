package monitor

import (
	"net/http"
	"strconv"

	"easy_proxies/internal/reqtrace"
)

// handleRequestTimings exposes the recent request timeline (phases + first
// byte) for the dashboard latency panel.
func (s *Server) handleRequestTimings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 500 {
			limit = n
		}
	}
	writeJSON(w, map[string]any{"records": reqtrace.Default().Snapshot(limit)})
}
