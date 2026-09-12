package httpapi

import (
	"bufio"
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"termux-panel/internal/auth"
	"termux-panel/internal/config"
	"termux-panel/internal/files"
	"termux-panel/internal/metrics"
	"termux-panel/internal/supervisor"
)

// TestMetricsStreamDeliversEvents runs the SSE path end to end against a real
// server with a running sampler.
//
// It exists because every way this stream has broken has been silent: a sampler
// that stopped collecting, or a response writer that could not be flushed, both
// leave a connection that opens fine and then says nothing. A recorder-based test
// cannot tell the difference, so this one uses the real transport and insists on
// seeing a second event — the first is replayed from Latest() and would still
// arrive from a frozen sampler.
func TestMetricsStreamDeliversEvents(t *testing.T) {
	hash, err := config.HashPassword(testPassword)
	if err != nil {
		t.Fatalf("hashing test password: %v", err)
	}
	fileMgr, err := files.New([]config.FileRoot{{Name: "data", Path: t.TempDir(), Write: true}})
	if err != nil {
		t.Fatalf("files.New: %v", err)
	}

	// Fast cadence so the test does not have to wait three seconds per sample.
	sampler := metrics.NewSampler(150*time.Millisecond, 1, t.TempDir())
	samplerCtx, stopSampler := context.WithCancel(context.Background())
	defer stopSampler()
	go sampler.Run(samplerCtx)

	handler := New(Deps{
		Auth:    auth.NewManager(hash, time.Hour),
		Sampler: sampler,
		Super:   supervisor.New(nil),
		Files:   fileMgr,
		Static:  fstest.MapFS{"index.html": {Data: []byte("<title>panel</title>")}},
		Version: "test",
	}).Handler()

	srv := httptest.NewServer(handler)
	defer srv.Close()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New: %v", err)
	}
	client := &http.Client{Jar: jar}

	login, err := client.Post(srv.URL+"/api/login", "application/json",
		strings.NewReader(`{"password":"`+testPassword+`"}`))
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	login.Body.Close()
	if login.StatusCode != http.StatusOK {
		t.Fatalf("login = %d, want 200", login.StatusCode)
	}

	streamCtx, cancelStream := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelStream()

	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, srv.URL+"/api/metrics/stream", nil)
	if err != nil {
		t.Fatalf("building the stream request: %v", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("opening the stream: %v", err)
	}
	defer resp.Body.Close()

	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", got)
	}

	var events int
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		if !strings.HasPrefix(scanner.Text(), "data: ") {
			continue
		}
		events++
		if events == 2 {
			return // two samples means the sampler is advancing, not just replaying
		}
	}
	t.Fatalf("stream ended after %d events (scanner error: %v)", events, scanner.Err())
}
