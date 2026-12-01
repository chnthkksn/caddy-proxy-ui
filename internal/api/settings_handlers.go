package api

import "net/http"

// settingsResponse is read-only on purpose: everything here is set by
// environment variable at startup, so the UI surfaces it for troubleshooting
// instead of offering fields that couldn't actually take effect.
type settingsResponse struct {
	CaddyAdminURL string `json:"caddy_admin_url"`
	Version       string `json:"version"`
	TOTPEnabled   bool   `json:"totp_enabled"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	paths := s.proxy.Paths()
	totpEnabled, err := s.auth.TOTPEnabled()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	writeJSON(w, http.StatusOK, settingsResponse{
		CaddyAdminURL: paths.CaddyAdminURL,
		Version:       s.version,
		TOTPEnabled:   totpEnabled,
	})
}
