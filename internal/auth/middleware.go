package auth

import (
	"crypto/subtle"
	"net/http"
)

// Require wraps next so only authenticated requests reach it.
//
// Safe methods pass on a valid session alone. Anything that changes state must
// also echo the session's CSRF token, which a cross-site page cannot read even
// if the browser were to attach the cookie.
func (m *Manager) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, ok := m.session(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "not authenticated")
			return
		}

		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			// no CSRF token required for safe methods
		default:
			given := r.Header.Get(HeaderCSRF)
			if subtle.ConstantTimeCompare([]byte(given), []byte(sess.csrf)) != 1 {
				writeError(w, http.StatusForbidden, "csrf token mismatch")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (m *Manager) session(r *http.Request) (session, bool) {
	cookie, err := r.Cookie(CookieName)
	if err != nil || cookie.Value == "" {
		return session{}, false
	}
	return m.lookup(cookie.Value)
}

// Token returns the session token carried by the request, if any.
func Token(r *http.Request) string {
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// CSRF returns the CSRF token for the request's session.
func (m *Manager) CSRF(r *http.Request) (string, bool) {
	sess, ok := m.session(r)
	if !ok {
		return "", false
	}
	return sess.csrf, true
}

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	// Hand-rolled so this package needs no JSON dependency; msg is always a
	// package-local literal.
	_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
}
