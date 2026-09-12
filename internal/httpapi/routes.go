package httpapi

import (
	"io"
	"net/http"
	"path"
	"strings"
)

// Handler builds the complete routing tree.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public: login must be reachable without a session, and /api/me is how
	// the frontend discovers whether it already has one.
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("GET /api/me", s.handleMe)

	// Everything else under /api/ requires a session. More specific patterns
	// above win, so the two public routes are not shadowed by this mount.
	api := http.NewServeMux()
	api.HandleFunc("POST /api/logout", s.handleLogout)

	api.HandleFunc("GET /api/metrics/history", s.handleMetricsHistory)
	api.HandleFunc("GET /api/metrics/stream", s.handleMetricsStream)
	api.HandleFunc("GET /api/metrics/self", s.handleSelf)
	api.HandleFunc("GET /api/metrics/sources", s.handleMetricSources)

	api.HandleFunc("GET /api/services", s.handleServiceList)
	api.HandleFunc("POST /api/services", s.handleServiceCreate)
	api.HandleFunc("PUT /api/services/{name}", s.handleServiceUpdate)
	api.HandleFunc("DELETE /api/services/{name}", s.handleServiceDelete)
	api.HandleFunc("POST /api/services/{name}/{action}", s.handleServiceAction)
	api.HandleFunc("GET /api/services/{name}/logs", s.handleServiceLogs)
	api.HandleFunc("GET /api/services/{name}/logs/stream", s.handleServiceLogStream)

	api.HandleFunc("GET /api/files/roots", s.handleFileRoots)
	api.HandleFunc("GET /api/files/list", s.handleFileList)
	api.HandleFunc("GET /api/files/read", s.handleFileRead)
	api.HandleFunc("GET /api/files/download", s.handleFileDownload)
	api.HandleFunc("PUT /api/files/write", s.handleFileWrite)
	api.HandleFunc("POST /api/files/upload", s.handleFileUpload)
	api.HandleFunc("POST /api/files/extract", s.handleFileExtract)
	api.HandleFunc("POST /api/files/mkdir", s.handleFileMkdir)
	api.HandleFunc("POST /api/files/rename", s.handleFileRename)
	api.HandleFunc("POST /api/files/move", s.handleFileMove)
	api.HandleFunc("POST /api/files/copy", s.handleFileCopy)
	api.HandleFunc("POST /api/files/delete", s.handleFileDelete)

	if s.deps.Term != nil {
		api.Handle("GET /api/term", s.deps.Term)
	}
	if s.deps.Settings != nil {
		api.HandleFunc("GET /api/settings", s.handleSettingsGet)
		api.HandleFunc("PUT /api/settings", s.handleSettingsPut)
		api.HandleFunc("GET /api/settings/zones", s.handleSettingsZones)
	}

	mux.Handle("/api/", s.deps.Auth.Require(api))
	mux.Handle("/", s.staticHandler())

	return securityHeaders(mux)
}

// staticHandler serves the frontend and falls back to index.html for unknown
// paths, which is what makes Vue Router's history mode survive a refresh on a
// deep link.
func (s *Server) staticHandler() http.Handler {
	fileServer := http.FileServer(http.FS(s.deps.Static))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean(r.URL.Path)
		name := strings.TrimPrefix(clean, "/")

		if name == "" || name == "." {
			s.serveIndex(w, r)
			return
		}

		f, err := s.deps.Static.Open(name)
		if err != nil {
			s.serveIndex(w, r) // unknown path: let the SPA router decide
			return
		}
		info, statErr := f.Stat()
		f.Close()
		if statErr != nil || info.IsDir() {
			s.serveIndex(w, r)
			return
		}

		// Vite emits content-hashed asset names, so they are safe to pin.
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		gzipIfWanted(w, r, fileServer).ServeHTTP(w, r)
	})
}

// serveIndex always responds 200 with the shell document. It is deliberately
// uncached: the asset filenames inside it change on every build.
func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	f, err := s.deps.Static.Open("index.html")
	if err != nil {
		http.Error(w, "frontend not built", http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, "frontend not built", http.StatusNotFound)
		return
	}
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		http.Error(w, "frontend not seekable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "index.html", info.ModTime(), rs)
}

// securityHeaders applies defence-in-depth headers. The CSP allows no remote
// origins at all: the panel must work on a LAN with no internet, so every asset
// and font is local by construction.
func securityHeaders(next http.Handler) http.Handler {
	const csp = "default-src 'self'; " +
		"script-src 'self'; " +
		"style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' data:; " +
		"font-src 'self' data:; " +
		"connect-src 'self' ws: wss:; " +
		"frame-ancestors 'none'; " +
		"base-uri 'none'; " +
		"form-action 'none'"

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
