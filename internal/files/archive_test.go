package files

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestSafeRel(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"a.txt", "a.txt", true},
		{"folder/sub/a.txt", "folder/sub/a.txt", true},
		{`folder\sub\a.txt`, "folder/sub/a.txt", true},
		{"/etc/passwd", "", false},
		{"../etc/passwd", "", false},
		{"sub/../../etc/passwd", "", false},
		{".", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := SafeRel(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("SafeRel(%q) = (%q, %v), want (%q, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestArchiveKind(t *testing.T) {
	cases := map[string]string{
		"a.zip":     "zip",
		"a.tar":     "tar",
		"a.tar.gz":  "targz",
		"A.TGZ":     "targz",
		"a.tar.bz2": "tarbz2",
		"a.tbz2":    "tarbz2",
		"a.gzh.gz":  "gz",
		"a.bz2":     "bz2",
		"a.xz":      "unknown",
		"a.7z":      "unknown",
		"a.txt":     "unknown",
	}
	for name, want := range cases {
		if got := ArchiveKind(name); got != want {
			t.Errorf("ArchiveKind(%q) = %q, want %q", name, got, want)
		}
	}
}

func writeTarGz(t *testing.T, content map[string]string) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range content {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}
		if len(name) > 0 && name[len(name)-1] == '/' {
			hdr.Typeflag = tar.TypeDir
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header: %v", err)
		}
		if hdr.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(body)); err != nil {
				t.Fatalf("tar write: %v", err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return bytes.NewReader(buf.Bytes())
}

func writeZip(t *testing.T, content map[string]string) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range content {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return bytes.NewReader(buf.Bytes())
}

func assertFile(t *testing.T, root, rel, want string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", rel, got, want)
	}
}

// TestExtractTarGz verifies a directory tree and a nested file are reconstructed.
func TestExtractTarGz(t *testing.T) {
	m, root := newTestManager(t, true)
	body := writeTarGz(t, map[string]string{
		"out/":        "",
		"out/a.txt":   "alpha",
		"out/sub/b.txt": "beta",
	})
	if err := m.ExtractArchive("data", "dest", "out.tar.gz", body); err != nil {
		t.Fatalf("ExtractArchive: %v", err)
	}
	assertFile(t, root, "dest/out/a.txt", "alpha")
	assertFile(t, root, "dest/out/sub/b.txt", "beta")
}

// TestExtractZipStream verifies a zip extracted from a streaming reader lands
// with its directory structure intact.
func TestExtractZipStream(t *testing.T) {
	m, root := newTestManager(t, true)
	body := writeZip(t, map[string]string{
		"pkg/one.txt": "1",
		"pkg/two.txt": "2",
	})
	if err := m.ExtractArchive("data", "unzip", "pkg.zip", body); err != nil {
		t.Fatalf("ExtractArchive: %v", err)
	}
	assertFile(t, root, "unzip/pkg/one.txt", "1")
	assertFile(t, root, "unzip/pkg/two.txt", "2")
}

// TestExtractRejectsTraversal covers the security guarantee: an archive entry
// that tries to escape the root must be refused rather than written.
func TestExtractRejectsTraversal(t *testing.T) {
	m, _ := newTestManager(t, true)
	body := writeTarGz(t, map[string]string{
		"../escape.txt": "leak",
	})
	if err := m.ExtractArchive("data", "dest", "bad.tar.gz", body); err != ErrOutsideRoot {
		t.Fatalf("ExtractArchive = %v, want ErrOutsideRoot", err)
	}

	z := writeZip(t, map[string]string{"../../etc/secret": "x"})
	if err := m.ExtractArchive("data", "dest", "bad.zip", z); err != ErrOutsideRoot {
		t.Fatalf("zip ExtractArchive = %v, want ErrOutsideRoot", err)
	}
}

// TestExtractSingleGz checks a bare .gz that wraps one file drops the suffix.
func TestExtractSingleGz(t *testing.T) {
	m, root := newTestManager(t, true)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write([]byte("payload")); err != nil {
		t.Fatal(err)
	}
	gz.Close()

	if err := m.ExtractArchive("data", "d", "note.txt.gz", bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatalf("ExtractArchive: %v", err)
	}
	assertFile(t, root, "d/note.txt", "payload")
}

// TestExtractUnknownFormat is rejected so the client can tell the user the
// format is unsupported rather than failing obscurely.
func TestExtractUnknownFormat(t *testing.T) {
	m, _ := newTestManager(t, true)
	err := m.ExtractArchive("data", "d", "img.xz", bytes.NewReader(nil))
	if err == nil || err.Error() != "unsupported archive type: .xz" {
		t.Fatalf("got %v, want unsupported archive type: .xz", err)
	}
}

// TestResolveCreateRejectsSymlinkAncestor covers the case a folder upload or a
// deep archive entry could otherwise slip through: the path does not exist yet,
// so there is nothing to Lstat, but one of its ancestors is a link out of the
// root.
func TestResolveCreateRejectsSymlinkAncestor(t *testing.T) {
	m, root := newTestManager(t, true)

	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Skipf("symlinks unavailable in this environment: %v", err)
	}

	if _, _, err := m.resolveCreate("data", "escape/sub/new.txt"); err != ErrOutsideRoot {
		t.Errorf("resolveCreate through an escaping symlink = %v, want ErrOutsideRoot", err)
	}
	if err := m.Upload("data", "escape/sub/new.txt", bytes.NewReader([]byte("x"))); err != ErrOutsideRoot {
		t.Errorf("Upload through an escaping symlink = %v, want ErrOutsideRoot", err)
	}
}

// TestResolveCreateBuildsDeepPaths is the behaviour Upload and extraction rely
// on: resolve has to succeed for a path whose parents do not exist yet.
func TestResolveCreateBuildsDeepPaths(t *testing.T) {
	m, root := newTestManager(t, true)

	got, _, err := m.resolveCreate("data", "a/b/c/d.txt")
	if err != nil {
		t.Fatalf("resolveCreate: %v", err)
	}
	if want := filepath.Join(root, "a", "b", "c", "d.txt"); got != want {
		t.Errorf("resolveCreate = %q, want %q", got, want)
	}

	if err := m.Upload("data", "a/b/c/d.txt", bytes.NewReader([]byte("deep"))); err != nil {
		t.Fatalf("Upload into a missing tree: %v", err)
	}
	assertFile(t, root, "a/b/c/d.txt", "deep")
}

// TestExtractBz2 round-trips a bzip2 stream of a single file. The compressed
// blob for "bb" is a fixed literal so the test needs no bzip2 encoder import.
func TestExtractBz2(t *testing.T) {
	m, root := newTestManager(t, true)
	blob := []byte{
		0x42, 0x5a, 0x68, 0x39, 0x31, 0x41, 0x59, 0x26, 0x53, 0x59, 0x9b, 0x78, 0xa2, 0x1e,
		0x00, 0x00, 0x00, 0x81, 0x00, 0x10, 0x00, 0x20, 0x00, 0x21, 0x18, 0x46, 0xc2, 0xee,
		0x48, 0xa7, 0x0a, 0x12, 0x13, 0x6f, 0x14, 0x43, 0xc0,
	}
	if err := m.ExtractArchive("data", "b", "data.bz2", bytes.NewReader(blob)); err != nil {
		t.Fatalf("ExtractArchive: %v", err)
	}
	assertFile(t, root, "b/data", "bb")
}
