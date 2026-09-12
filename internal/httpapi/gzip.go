package httpapi

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
)

// gzipIfWanted compresses static assets when the client asks for it. It is
// applied only to the static handler — never to the API, and never to the SSE
// streams, where buffering would delay events indefinitely.
func gzipIfWanted(w http.ResponseWriter, r *http.Request, next http.Handler) http.Handler {
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		return next
	}
	if !compressible(r.URL.Path) {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		// Length refers to the identity encoding and would be wrong once the
		// body is compressed.
		w.Header().Del("Content-Length")

		gz := gzip.NewWriter(w)
		defer gz.Close()
		next.ServeHTTP(&gzipResponseWriter{ResponseWriter: w, gz: gz}, r)
	})
}

func compressible(p string) bool {
	switch {
	case strings.HasSuffix(p, ".js"),
		strings.HasSuffix(p, ".css"),
		strings.HasSuffix(p, ".json"),
		strings.HasSuffix(p, ".svg"),
		strings.HasSuffix(p, ".map"),
		strings.HasSuffix(p, ".html"):
		return true
	}
	return false
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz io.Writer
}

func (w *gzipResponseWriter) Write(b []byte) (int, error) { return w.gz.Write(b) }
