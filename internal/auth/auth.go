// Package auth provides single-password session authentication for the panel.
//
// The panel can start a shell and rewrite files, so every route except login
// is gated. Sessions are server-side: the cookie carries only an opaque random
// token, and a CSRF token guards state-changing requests.
package auth

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"sync"
	"time"

	"termux-panel/internal/config"
)

const (
	// CookieName is intentionally generic; the value is opaque either way.
	CookieName = "panel_session"
	// HeaderCSRF is where the client echoes the CSRF token.
	HeaderCSRF = "X-CSRF-Token"

	maxFailures  = 5
	lockoutBase  = 15 * time.Second
	sessionSweep = 10 * time.Minute
)

// ErrLockedOut is returned while login is throttled.
var ErrLockedOut = errors.New("too many failed attempts, try again shortly")

// ErrBadPassword is returned for a wrong password.
var ErrBadPassword = errors.New("incorrect password")

type session struct {
	csrf    string
	expires time.Time
}

// Manager holds live sessions and the login throttle.
type Manager struct {
	ttl  time.Duration
	hash string

	mu          sync.Mutex
	sessions    map[string]session
	failures    int
	lockedUntil time.Time
}

// NewManager builds a manager for the configured password hash and TTL.
func NewManager(passwordHash string, ttl time.Duration) *Manager {
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	return &Manager{
		ttl:      ttl,
		hash:     passwordHash,
		sessions: make(map[string]session),
	}
}

// Configured reports whether a password has been set. Without one the panel
// refuses to serve anything, rather than defaulting to open access.
func (m *Manager) Configured() bool { return m.hash != "" }

func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// Login verifies the password and, on success, issues a session. It returns
// the session token and the CSRF token for that session.
func (m *Manager) Login(password string) (token, csrf string, err error) {
	m.mu.Lock()
	if time.Now().Before(m.lockedUntil) {
		m.mu.Unlock()
		return "", "", ErrLockedOut
	}
	m.mu.Unlock()

	// Hashing happens outside the lock: argon2 is deliberately slow and must
	// not block session lookups.
	if !config.VerifyPassword(password, m.hash) {
		m.mu.Lock()
		m.failures++
		if m.failures >= maxFailures {
			// Back off further on each additional burst of failures.
			m.lockedUntil = time.Now().Add(lockoutBase * time.Duration(m.failures-maxFailures+1))
		}
		m.mu.Unlock()
		return "", "", ErrBadPassword
	}

	token, err = randomToken()
	if err != nil {
		return "", "", err
	}
	csrf, err = randomToken()
	if err != nil {
		return "", "", err
	}

	m.mu.Lock()
	m.failures = 0
	m.lockedUntil = time.Time{}
	m.sessions[token] = session{csrf: csrf, expires: time.Now().Add(m.ttl)}
	m.mu.Unlock()
	return token, csrf, nil
}

// Logout drops a session.
func (m *Manager) Logout(token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, token)
}

// lookup returns the session for a token if it is still valid.
func (m *Manager) lookup(token string) (session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[token]
	if !ok {
		return session{}, false
	}
	if time.Now().After(s.expires) {
		delete(m.sessions, token)
		return session{}, false
	}
	return s, true
}

// Sweep removes expired sessions; run it periodically.
func (m *Manager) Sweep() {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	for token, s := range m.sessions {
		if now.After(s.expires) {
			delete(m.sessions, token)
		}
	}
}

// RunSweeper drops expired sessions until done is closed.
func (m *Manager) RunSweeper(done <-chan struct{}) {
	ticker := time.NewTicker(sessionSweep)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			m.Sweep()
		}
	}
}

// SetCookie writes the session cookie. Secure is deliberately not set: the
// panel is served over plain HTTP on a LAN address, and a Secure cookie would
// simply never be sent.
func (m *Manager) SetCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(m.ttl.Seconds()),
	})
}

// ClearCookie expires the session cookie.
func (m *Manager) ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
}
