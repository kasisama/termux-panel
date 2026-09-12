package httpapi

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

const testPassword = "correct-horse-battery"

// newTestServer wires the real handler tree over test doubles, so these tests
// cover the routing, auth middleware and SPA fallback that cannot be exercised
// by cross-compiling alone.
func newTestServer(t *testing.T) http.Handler {
	h, _, _ := newTestServerWithRoot(t)
	return h
}

// newTestServerWithRoot also returns the directory behind the "data" file root
// and the config backing the settings routes, for the tests that need to inspect
// what a request actually changed on disk.
func newTestServerWithRoot(t *testing.T) (http.Handler, string, *config.Config) {
	t.Helper()

	hash, err := config.HashPassword(testPassword)
	if err != nil {
		t.Fatalf("hashing test password: %v", err)
	}

	root := t.TempDir()
	fileMgr, err := files.New([]config.FileRoot{{Name: "data", Path: root, Write: true}})
	if err != nil {
		t.Fatalf("files.New: %v", err)
	}

	static := fstest.MapFS{
		"index.html":    {Data: []byte("<!doctype html><title>panel</title>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}

	// A real Config over a temp file rather than a stub: the settings routes are
	// only worth anything if the change reaches the YAML, and the validation they
	// rely on lives there too.
	cfg, err := config.Load(filepath.Join(t.TempDir(), "panel.yaml"))
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}

	// The service list is editable over HTTP, so persistence has to be wired for
	// those routes to do anything; here it just goes to memory.
	super := supervisor.New(nil)
	super.SetPersist(func([]config.Service) error { return nil })

	handler := New(Deps{
		Auth:     auth.NewManager(hash, time.Hour),
		Sampler:  metrics.NewSampler(time.Second, 1, t.TempDir()),
		Super:    super,
		Files:    fileMgr,
		Settings: cfg,
		Static:   static,
		Version:  "test",
	}).Handler()
	return handler, root, cfg
}

func postJSON(path, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func TestApiRequiresAuthentication(t *testing.T) {
	h := newTestServer(t)

	for _, path := range []string{"/api/services", "/api/files/roots", "/api/metrics/history"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without a session = %d, want 401", path, rec.Code)
		}
	}
}

func TestWrongPasswordIsRejected(t *testing.T) {
	h := newTestServer(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, postJSON("/api/login", `{"password":"wrong"}`))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("login with a wrong password = %d, want 401", rec.Code)
	}
}

// login returns the session cookie and CSRF token for a successful login.
func login(t *testing.T, h http.Handler) (*http.Cookie, string) {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, postJSON("/api/login", `{"password":"`+testPassword+`"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("login = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}

	var body struct {
		CSRF string `json:"csrf"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding login response: %v", err)
	}
	if body.CSRF == "" {
		t.Fatal("login did not return a CSRF token")
	}

	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				t.Error("session cookie must be HttpOnly and SameSite=Strict")
			}
			return c, body.CSRF
		}
	}
	t.Fatal("login did not set a session cookie")
	return nil, ""
}

func TestAuthenticatedReadWorks(t *testing.T) {
	h := newTestServer(t)
	cookie, _ := login(t, h)

	req := httptest.NewRequest(http.MethodGet, "/api/services", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/services with a session = %d, want 200", rec.Code)
	}
}

// TestMutationRequiresCSRFToken checks that the token is enforced in the
// middleware, before the handler runs: the service below does not exist, so a
// 404 would mean the CSRF check was skipped.
func TestMutationRequiresCSRFToken(t *testing.T) {
	h := newTestServer(t)
	cookie, csrf := login(t, h)

	req := postJSON("/api/services/ghost/start", "")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("mutation without a CSRF token = %d, want 403", rec.Code)
	}

	req = postJSON("/api/services/ghost/start", "")
	req.AddCookie(cookie)
	req.Header.Set(auth.HeaderCSRF, csrf)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("mutation with a valid CSRF token = %d, want 404 for the unknown service", rec.Code)
	}
}

// TestSPAFallback is the behaviour that lets Vue Router use history mode: a
// refresh on a client-side route must return the app shell, not a 404.
func TestSPAFallbackServesIndex(t *testing.T) {
	h := newTestServer(t)

	for _, path := range []string{"/", "/services", "/files/deep/link"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, rec.Code)
			continue
		}
		if !strings.Contains(rec.Body.String(), "<title>panel</title>") {
			t.Errorf("GET %s did not return the app shell", path)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("GET %s Cache-Control = %q, want no-cache", path, got)
		}
	}
}

func TestHashedAssetsArePinned(t *testing.T) {
	h := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /assets/app.js = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("content-hashed assets should be immutable, got %q", rec.Header().Get("Cache-Control"))
	}
}

func TestSecurityHeadersArePresent(t *testing.T) {
	h := newTestServer(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "no-referrer",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("CSP should restrict to same-origin, got %q", csp)
	}
}

func TestLogoutInvalidatesTheSession(t *testing.T) {
	h := newTestServer(t)
	cookie, csrf := login(t, h)

	req := postJSON("/api/logout", "")
	req.AddCookie(cookie)
	req.Header.Set(auth.HeaderCSRF, csrf)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout = %d, want 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/services", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("reusing a logged-out session = %d, want 401", rec.Code)
	}
}

// session bundles what an authenticated caller needs, so the tests below read as
// a sequence of API calls rather than request plumbing.
type session struct {
	h      http.Handler
	cookie *http.Cookie
	csrf   string
}

func newSession(t *testing.T, h http.Handler) session {
	t.Helper()
	cookie, csrf := login(t, h)
	return session{h: h, cookie: cookie, csrf: csrf}
}

func (s session) do(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(s.cookie)
	req.Header.Set(auth.HeaderCSRF, s.csrf)
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	return rec
}

// multipart posts a multipart/form-data body with one file part per entry, the
// key being the part filename so the upload handler sees the relative path.
func (s session) multipart(path string, files map[string]string) *httptest.ResponseRecorder {
	body := new(bytes.Buffer)
	mw := multipart.NewWriter(body)
	for name, content := range files {
		part, err := mw.CreateFormFile("file", name)
		if err != nil {
			panic(err)
		}
		part.Write([]byte(content))
	}
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(s.cookie)
	req.Header.Set(auth.HeaderCSRF, s.csrf)
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	return rec
}

// TestServiceLifecycleOverHTTP walks the whole editing flow the services page
// performs: create, list, rename, delete.
func TestServiceLifecycleOverHTTP(t *testing.T) {
	s := newSession(t, newTestServer(t))

	rec := s.do(http.MethodPost, "/api/services", `{"name":"web","command":"sleep 60"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d, want 201 (body: %s)", rec.Code, rec.Body.String())
	}

	var created struct {
		Name       string `json:"name"`
		State      string `json:"state"`
		StopSignal string `json:"stop_signal"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decoding the created service: %v", err)
	}
	if created.Name != "web" || created.State != "stopped" || created.StopSignal != "TERM" {
		t.Errorf("created service = %+v, want web/stopped/TERM", created)
	}

	rec = s.do(http.MethodGet, "/api/services", "")
	if !strings.Contains(rec.Body.String(), `"name":"web"`) {
		t.Errorf("the new service is missing from the list: %s", rec.Body.String())
	}

	// Creating it twice is a conflict, not a second service.
	if rec = s.do(http.MethodPost, "/api/services", `{"name":"web","command":"sleep 60"}`); rec.Code != http.StatusConflict {
		t.Errorf("duplicate create = %d, want 409", rec.Code)
	}

	rec = s.do(http.MethodPut, "/api/services/web", `{"name":"api","command":"sleep 90","autorestart":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, `"name":"api"`) {
		t.Errorf("update did not rename the service: %s", body)
	}

	if rec = s.do(http.MethodDelete, "/api/services/api", ""); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if rec = s.do(http.MethodDelete, "/api/services/api", ""); rec.Code != http.StatusNotFound {
		t.Errorf("deleting it twice = %d, want 404", rec.Code)
	}
}

func TestServiceCreateRejectsBadDefinitions(t *testing.T) {
	s := newSession(t, newTestServer(t))

	for _, body := range []string{
		`{"name":"","command":"sleep 60"}`,
		`{"name":"has/slash","command":"sleep 60"}`,
		`{"name":"web","command":""}`,
		`{"name":"web","command":"sleep 60","dir":"relative"}`,
		`{"name":"web","command":"sleep 60","stop_signal":"NOPE"}`,
	} {
		if rec := s.do(http.MethodPost, "/api/services", body); rec.Code != http.StatusBadRequest {
			t.Errorf("create %s = %d, want 400", body, rec.Code)
		}
	}
}

// TestServiceMutationsRequireCSRF checks the new verbs are behind the same guard
// as the existing ones; PUT and DELETE are easy to add to a router and forget.
func TestServiceMutationsRequireCSRF(t *testing.T) {
	h := newTestServer(t)
	cookie, _ := login(t, h)

	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/services", `{"name":"web","command":"sleep 60"}`},
		{http.MethodPut, "/api/services/web", `{"name":"web","command":"sleep 60"}`},
		{http.MethodDelete, "/api/services/web", ""},
		{http.MethodPost, "/api/files/move", `{"from_root":"data","from":"a","to_root":"data","to":"b"}`},
		{http.MethodPost, "/api/files/copy", `{"from_root":"data","from":"a","to_root":"data","to":"b"}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s without a CSRF token = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}
}

func TestFileMoveAndCopyOverHTTP(t *testing.T) {
	h, root, _ := newTestServerWithRoot(t)
	s := newSession(t, h)

	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("seeding a file: %v", err)
	}
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatalf("seeding a directory: %v", err)
	}

	rec := s.do(http.MethodPost, "/api/files/copy",
		`{"from_root":"data","from":"note.txt","to_root":"data","to":"sub/copy.txt"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("copy = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}

	rec = s.do(http.MethodPost, "/api/files/move",
		`{"from_root":"data","from":"note.txt","to_root":"data","to":"sub/moved.txt"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("move = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}

	for _, rel := range []string{"sub/copy.txt", "sub/moved.txt"} {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Errorf("reading %s: %v", rel, err)
			continue
		}
		if string(got) != "hello" {
			t.Errorf("%s = %q, want %q", rel, got, "hello")
		}
	}
	if _, err := os.Lstat(filepath.Join(root, "note.txt")); !os.IsNotExist(err) {
		t.Error("the moved source is still present")
	}

	// Containment is enforced by the files package; this checks the handler
	// surfaces the refusal rather than a 500.
	rec = s.do(http.MethodPost, "/api/files/move",
		`{"from_root":"data","from":"sub","to_root":"nope","to":"x"}`)
	if rec.Code != http.StatusNotFound {
		t.Errorf("move into an unknown root = %d, want 404", rec.Code)
	}
}

// TestFileUploadPreservesFolderStructure checks that a part whose filename
// carries a directory component lands under that path — the browser sends a
// folder selection that way — and that a traversing name is still refused.
func TestFileUploadPreservesFolderStructure(t *testing.T) {
	h, root, _ := newTestServerWithRoot(t)
	s := newSession(t, h)

	// A folder selection arrives as one part per file, named "folder/sub/a.txt";
	// the server must reconstruct the tree rather than flatten it.
	s.multipart("/api/files/upload?root=data&path=incoming", map[string]string{
		"folder/sub/a.txt": "alpha",
		"b.txt":            "beta",
	})
	got, err := os.ReadFile(filepath.Join(root, "incoming/folder/sub/a.txt"))
	if err != nil {
		t.Fatalf("folder structure not preserved: %v", err)
	}
	if string(got) != "alpha" {
		t.Errorf("a.txt = %q, want %q", got, "alpha")
	}
	if got, err := os.ReadFile(filepath.Join(root, "incoming/b.txt")); err != nil || string(got) != "beta" {
		t.Errorf("flat file not uploaded correctly: %q (err %v)", got, err)
	}

	// Keeping the client's relative path means the traversal check has to happen
	// here rather than in multipart's own filepath.Base.
	rec := s.multipart("/api/files/upload?root=data&path=incoming", map[string]string{
		"../escaped.txt": "nope",
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("upload with a traversing filename = %d, want 400", rec.Code)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(root), "escaped.txt")); err == nil {
		t.Error("a traversing upload escaped the root")
	}
}

// TestFileExtractEndpoint round-trips an on-disk archive through the extract
// endpoint, including the default-destination (same folder) behaviour.
func TestFileExtractEndpoint(t *testing.T) {
	h, root, _ := newTestServerWithRoot(t)
	s := newSession(t, h)

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	writeTarFile(t, tw, "pkg/main.txt", "hi")
	tw.Close()
	gz.Close()

	if err := os.WriteFile(filepath.Join(root, "bundle.tar.gz"), buf.Bytes(), 0o644); err != nil {
		t.Fatalf("seeding archive: %v", err)
	}

	// Empty dest defaults to the archive's own directory.
	rec := s.do(http.MethodPost, "/api/files/extract", `{"root":"data","path":"bundle.tar.gz","dest":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("extract = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(root, "pkg/main.txt"))
	if err != nil || string(got) != "hi" {
		t.Fatalf("default-dest extract failed: %q (err %v)", got, err)
	}

	// An explicit dest that does not exist yet is created.
	rec = s.do(http.MethodPost, "/api/files/extract", `{"root":"data","path":"bundle.tar.gz","dest":"out/deep"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("extract into a new dest = %d (body: %s)", rec.Code, rec.Body.String())
	}
	if got, err := os.ReadFile(filepath.Join(root, "out/deep/pkg/main.txt")); err != nil || string(got) != "hi" {
		t.Errorf("explicit-dest extract failed: %q (err %v)", got, err)
	}

	// A format no stdlib decoder covers is a 400, not a 500: the frontend turns
	// that into "this format is not supported yet".
	if err := os.WriteFile(filepath.Join(root, "image.xz"), []byte("not really xz"), 0o644); err != nil {
		t.Fatalf("seeding xz: %v", err)
	}
	rec = s.do(http.MethodPost, "/api/files/extract", `{"root":"data","path":"image.xz","dest":""}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("extracting .xz = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "unsupported archive type") {
		t.Errorf("unhelpful error for .xz: %s", rec.Body.String())
	}
}

func writeTarFile(t *testing.T, tw *tar.Writer, name, content string) {
	t.Helper()
	if err := tw.WriteHeader(&tar.Header{
		Name:     name,
		Mode:     0o644,
		Size:     int64(len(content)),
		Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
}

func TestMetricSourcesAreReported(t *testing.T) {
	s := newSession(t, newTestServer(t))

	rec := s.do(http.MethodGet, "/api/metrics/sources", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/metrics/sources = %d, want 200", rec.Code)
	}

	var body struct {
		Sources []struct {
			Metric string `json:"metric"`
			OK     bool   `json:"ok"`
		} `json:"sources"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding sources: %v", err)
	}

	// Every metric the overview can grey out must be described, or the UI has no
	// way to explain a missing number.
	want := map[string]bool{"cpu": false, "load": false, "network": false, "memory": false, "disk": false}
	for _, src := range body.Sources {
		delete(want, src.Metric)
	}
	if len(want) != 0 {
		t.Errorf("no source reported for %v", want)
	}
}

// TestBatterySettingsRoundTrip is the settings page's contract: what the browser
// saves has to reach the YAML file, because the whole reason the charge zone is
// configured by hand is that it cannot be rediscovered on the next start.
func TestBatterySettingsRoundTrip(t *testing.T) {
	h, _, cfg := newTestServerWithRoot(t)
	s := newSession(t, h)

	rec := s.do(http.MethodPut, "/api/settings",
		`{"battery":{"charge_zone_type":"soc","capacity_mah":4000}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}

	if got := cfg.BatterySettings(); got.ChargeZoneType != "soc" || got.CapacityMAh != 4000 {
		t.Errorf("in-memory settings = %+v, want soc/4000", got)
	}

	saved, err := os.ReadFile(cfg.Path())
	if err != nil {
		t.Fatalf("reading the saved config: %v", err)
	}
	for _, want := range []string{"charge_zone_type: soc", "capacity_mah: 4000"} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("panel.yaml does not contain %q; got:\n%s", want, saved)
		}
	}

	rec = s.do(http.MethodGet, "/api/settings", "")
	if !strings.Contains(rec.Body.String(), `"charge_zone_type":"soc"`) {
		t.Errorf("GET /api/settings did not return the saved value: %s", rec.Body.String())
	}
}

func TestBatterySettingsRejectsBadValues(t *testing.T) {
	s := newSession(t, newTestServer(t))

	for _, body := range []string{
		`{"battery":{"charge_zone_type":"../etc/passwd","capacity_mah":4000}}`,
		`{"battery":{"charge_zone_type":"soc","capacity_mah":-1}}`,
		`{"battery":{"charge_zone_type":"soc","capacity_mah":999999}}`,
	} {
		if rec := s.do(http.MethodPut, "/api/settings", body); rec.Code != http.StatusBadRequest {
			t.Errorf("PUT %s = %d, want 400", body, rec.Code)
		}
	}
}

// TestThermalZonesEndpointShape checks the settings page's dropdown source. The
// list is empty on a desktop, which is fine — what matters is that the route
// exists behind auth and answers with the documented envelope.
func TestThermalZonesEndpointShape(t *testing.T) {
	s := newSession(t, newTestServer(t))

	rec := s.do(http.MethodGet, "/api/settings/zones", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings/zones = %d, want 200", rec.Code)
	}
	var body struct {
		Zones []metrics.ThermalZone `json:"zones"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding zones: %v", err)
	}
}

func TestSettingsRequireAuthAndCSRF(t *testing.T) {
	h := newTestServer(t)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("GET /api/settings without a session = %d, want 401", rec.Code)
	}

	cookie, _ := login(t, h)
	req := httptest.NewRequest(http.MethodPut, "/api/settings",
		strings.NewReader(`{"battery":{"charge_zone_type":"soc","capacity_mah":1}}`))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("PUT /api/settings without a CSRF token = %d, want 403", rec.Code)
	}
}
