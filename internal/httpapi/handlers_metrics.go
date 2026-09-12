package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// sseKeepalive is the comment-frame interval that keeps intermediaries and
// mobile radios from dropping an idle stream.
const sseKeepalive = 20 * time.Second

// sseWriteTimeout bounds one write to a stream.
//
// The HTTP server deliberately sets no global WriteTimeout — these streams are
// meant to stay open for hours — but that leaves a write to a phone that has
// walked out of WiFi range blocking for the TCP retransmit timeout, holding the
// goroutine and its subscription the whole time. A per-write deadline is the
// bound that does not also sever a healthy stream.
const sseWriteTimeout = 15 * time.Second

// sseStream is an event-stream response.
type sseStream struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

// startSSE writes the preamble and returns the stream.
func startSSE(w http.ResponseWriter) (*sseStream, bool) {
	stream := &sseStream{w: w, rc: http.NewResponseController(w)}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	// Harmless here, but correct if the panel is ever put behind nginx.
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	if err := stream.rc.Flush(); err != nil {
		// No flusher means every event would sit in a buffer; that is not a
		// stream, so say so rather than pretend.
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return nil, false
	}
	return stream, true
}

func (s *sseStream) send(event string, v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.write(fmt.Sprintf("event: %s\ndata: %s\n\n", event, payload))
}

// ping sends a comment frame, which keeps the connection warm without the client
// having to understand an event type for it.
func (s *sseStream) ping() error { return s.write(": ping\n\n") }

func (s *sseStream) write(frame string) error {
	// A ResponseWriter that cannot take a deadline — a test recorder, or a
	// middleware that wraps the real one — is not a reason to refuse to stream.
	// The deadline is protection against a half-open connection, not a
	// correctness requirement.
	_ = s.rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))

	if _, err := io.WriteString(s.w, frame); err != nil {
		return err
	}
	return s.rc.Flush()
}

// handleMetricsHistory serves the retained window, downsampled so the response
// stays small enough to be worth sending over wifi.
func (s *Server) handleMetricsHistory(w http.ResponseWriter, r *http.Request) {
	points := 600
	if raw := r.URL.Query().Get("points"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 5000 {
			points = n
		}
	}
	samples := s.deps.Sampler.HistoryDownsampled(points)
	writeJSON(w, http.StatusOK, map[string]any{
		"samples": samples,
		"points":  len(samples),
	})
}

func (s *Server) handleSelf(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Sampler.Self())
}

// handleMetricSources reports which counters this device actually exposes. The
// overview needs it to distinguish "0 %" from "cannot be measured", which on
// Android is a real distinction: proot substitutes a static /proc/stat rather
// than returning an error.
func (s *Server) handleMetricSources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"sources": s.deps.Sampler.Sources()})
}

func (s *Server) handleMetricsStream(w http.ResponseWriter, r *http.Request) {
	stream, ok := startSSE(w)
	if !ok {
		return
	}

	ch, cancel := s.deps.Sampler.Subscribe()
	defer cancel()

	// Paint immediately rather than waiting a full interval for the first tick.
	if latest, has := s.deps.Sampler.Latest(); has {
		if err := stream.send("sample", latest); err != nil {
			return
		}
	}

	ticker := time.NewTicker(sseKeepalive)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case sample, open := <-ch:
			if !open {
				return
			}
			if err := stream.send("sample", sample); err != nil {
				return
			}
		case <-ticker.C:
			if err := stream.ping(); err != nil {
				return
			}
		}
	}
}
