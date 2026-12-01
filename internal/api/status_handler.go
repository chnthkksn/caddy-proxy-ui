package api

import "net/http"

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	setupRequired, err := s.auth.SetupRequired()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check setup status")
		return
	}

	// The endpoint has to stay open, because the login page asks it whether
	// first-run setup is still needed — but the rest is nobody else's
	// business: the exact version is what you look up to find a matching
	// known vulnerability, and the host count says how much this box
	// fronts. Left out rather than zeroed, so the UI is never handed a
	// value it could show as fact. It also skips the Caddy reachability
	// check below, which fetched Caddy's config on every anonymous call.
	if !s.hasSession(r) {
		writeJSON(w, http.StatusOK, map[string]any{"setup_required": setupRequired})
		return
	}

	status, err := s.proxy.Status(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load status")
		return
	}

	body := map[string]any{
		"setup_required":  setupRequired,
		"caddy_connected": status.CaddyConnected,
		"host_count":      status.HostCount,
		"version":         s.version,
	}
	// Only present when a newer release is actually known. There is no
	// "you're up to date" to send: a check that failed and a version that
	// matches look the same from here, and only one of them is true.
	if latest := s.updates.Available(); latest != "" {
		body["update_available"] = latest
	}
	writeJSON(w, http.StatusOK, body)
}
