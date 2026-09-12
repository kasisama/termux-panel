package httpapi

import (
	"errors"
	"net/http"

	"termux-panel/internal/auth"
)

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}

	token, csrf, err := s.deps.Auth.Login(req.Password)
	if err != nil {
		code := http.StatusUnauthorized
		if errors.Is(err, auth.ErrLockedOut) {
			code = http.StatusTooManyRequests
		}
		writeErr(w, code, err.Error())
		return
	}

	s.deps.Auth.SetCookie(w, token)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"csrf":          csrf,
		"version":       s.deps.Version,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.deps.Auth.Logout(auth.Token(r))
	s.deps.Auth.ClearCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleMe lets the frontend discover on load whether its cookie is still
// good, and recover the CSRF token without a fresh login.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	csrf, ok := s.deps.Auth.CSRF(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": ok,
		"csrf":          csrf,
		"version":       s.deps.Version,
	})
}
