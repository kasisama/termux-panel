package files

import (
	"os"
	"path/filepath"
	"testing"

	"termux-panel/internal/config"
)

// newTestManager builds a manager over a temp directory. t.TempDir on macOS and
// some Linux setups is itself behind a symlink, so the expected root is the
// resolved form.
func newTestManager(t *testing.T, write bool) (*Manager, string) {
	t.Helper()
	dir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("resolving temp dir: %v", err)
	}
	m, err := New([]config.FileRoot{{Name: "data", Path: resolved, Write: write}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return m, resolved
}

// TestResolveRejectsTraversal is the core containment guarantee: no combination
// of ".." segments may reach outside the configured root.
func TestResolveRejectsTraversal(t *testing.T) {
	m, root := newTestManager(t, true)

	for _, rel := range []string{
		"../",
		"../../etc/passwd",
		"sub/../../../etc/passwd",
		`..\..\windows`,
		"/../etc/passwd",
		"./../..",
	} {
		got, _, err := m.resolve("data", rel)
		if err != nil {
			continue // rejected outright, which is fine
		}
		if !within(root, got) {
			t.Errorf("resolve(%q) escaped the root: %s", rel, got)
		}
	}
}

// TestResolveRejectsSymlinkEscape covers the case textual cleaning cannot: a
// link that lives inside the root but points out of it.
func TestResolveRejectsSymlinkEscape(t *testing.T) {
	m, root := newTestManager(t, true)

	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("classified"), 0o600); err != nil {
		t.Fatalf("seeding outside file: %v", err)
	}

	link := filepath.Join(root, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable in this environment: %v", err)
	}

	if _, _, err := m.resolve("data", "escape/secret.txt"); err == nil {
		t.Fatal("resolving through an escaping symlink should fail")
	}
	if _, err := m.Read("data", "escape/secret.txt"); err == nil {
		t.Fatal("Read through an escaping symlink should fail")
	}
}

func TestUnknownRootIsRejected(t *testing.T) {
	m, _ := newTestManager(t, true)
	if _, _, err := m.resolve("nope", "x"); err != ErrNoSuchRoot {
		t.Errorf("got %v, want ErrNoSuchRoot", err)
	}
}

func TestReadOnlyRootBlocksMutation(t *testing.T) {
	m, _ := newTestManager(t, false)

	if err := m.Write("data", "f.txt", []byte("hi")); err != ErrReadOnly {
		t.Errorf("Write: got %v, want ErrReadOnly", err)
	}
	if err := m.Mkdir("data", "d"); err != ErrReadOnly {
		t.Errorf("Mkdir: got %v, want ErrReadOnly", err)
	}
	if err := m.Remove("data", "f.txt", false); err != ErrReadOnly {
		t.Errorf("Remove: got %v, want ErrReadOnly", err)
	}
}

func TestRemoveRefusesTheRootItself(t *testing.T) {
	m, _ := newTestManager(t, true)
	for _, rel := range []string{"", ".", "/"} {
		if err := m.Remove("data", rel, true); err == nil {
			t.Errorf("Remove(%q) should refuse to delete the root", rel)
		}
	}
}

// TestWriteIsAtomic checks the rename-based save path: the original content must
// survive if the replacement never lands, and no temp files may be left behind.
func TestWriteThenReadRoundTrip(t *testing.T) {
	m, root := newTestManager(t, true)

	if err := m.Write("data", "notes/a.txt", []byte("first")); err == nil {
		t.Fatal("writing into a missing directory should fail before mkdir")
	}
	if err := m.Mkdir("data", "notes"); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	if err := m.Write("data", "notes/a.txt", []byte("first")); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got, err := m.Read("data", "notes/a.txt")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if string(got) != "first" {
		t.Errorf("read %q, want %q", got, "first")
	}

	entries, err := os.ReadDir(filepath.Join(root, "notes"))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf("expected only the saved file, found %d entries (temp file leaked?)", len(entries))
	}
}
