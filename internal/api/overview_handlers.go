package api

import (
	"net/http"

	"caddy-proxy-ui/internal/selfstats"
)

type overviewResponse struct {
	HostCount      int   `json:"host_count"`
	LiveHostCount  int   `json:"live_host_count"`
	FootprintBytes int64 `json:"footprint_bytes"`
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	resp := overviewResponse{FootprintBytes: selfstats.RSSBytes()}

	hosts, err := s.proxy.ListHosts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load hosts")
		return
	}
	resp.HostCount = len(hosts)
	for _, h := range hosts {
		if h.Enabled {
			resp.LiveHostCount++
		}
	}

	writeJSON(w, http.StatusOK, resp)
}
