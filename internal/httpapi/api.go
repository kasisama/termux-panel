// Package httpapi wires the panel's HTTP surface: a JSON API, two SSE streams,
// a WebSocket terminal, and the embedded single-page frontend.
package httpapi

import (
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net/http"

	"termux-panel/internal/auth"
	"termux-panel/internal/files"
	"termux-panel/internal/metrics"
	"termux-panel/internal/supervisor"
)

// maxJSONBody bounds request bodies for JSON endpoints. File uploads go
// through a separate streaming path and are not subject to this.
const maxJSONBody = 4 << 20

// Deps are the collaborators the API needs.
type Deps struct {
	Auth    *auth.Manager
	Sampler *metrics.Sampler
	Super   *supervisor.Supervisor
	Files   *files.Manager
	Term    http.Handler
	// Settings exposes the configuration the web UI may edit. Nil disables the
	// settings routes rather than serving a page that cannot save.
	Settings Settings
	// Static is the frontend filesystem: either the embedded web/dist or a
	// directory on disk when PANEL_WEB_DIR is set for UI development.
	Static  fs.FS
	Version string
}

// Server holds the API state.
type Server struct {
	deps Deps
}

// New builds the API server.
func New(deps Deps) *Server { return &Server{deps: deps} }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("httpapi: encoding response: %v", err)
	}
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// readJSON decodes a bounded request body, rejecting unknown fields so a
// typo in a client payload surfaces instead of being silently dropped.
func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxJSONBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return false
	}
	return true
}
