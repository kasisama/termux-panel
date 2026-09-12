package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"termux-panel/internal/config"
)

// newTwoRootManager builds a manager with two writable roots plus a read-only
// third, which is the shape that matters for move: on a phone /root and /sdcard
// are separate mounts, so a move between them cannot use rename.
func newTwoRootManager(t *testing.T) (*Manager, string, string) {
	t.Helper()

	resolve := func(dir string) string {
		out, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatalf("resolving temp dir: %v", err)
		}
		return out
	}
	a, b := resolve(t.TempDir()), resolve(t.TempDir())

	m, err := New([]config.FileRoot{
		{Name: "a", Path: a, Write: true},
		{Name: "b", Path: b, Write: true},
		{Name: "ro", Path: a, Write: false},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return m, a, b
}

func seedFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func TestMoveWithinRoot(t *testing.T) {
	m, root, _ := newTwoRootManager(t)
	seedFile(t, filepath.Join(root, "src", "note.txt"), "hello")
	if err := os.Mkdir(filepath.Join(root, "dst"), 0o755); err != nil {
		t.Fatalf("seeding the destination directory: %v", err)
	}

	if err := m.Move("a", "src/note.txt", "a", "dst/note.txt"); err != nil {
		t.Fatalf("Move: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "src", "note.txt")); !os.IsNotExist(err) {
		t.Error("the source still exists after a move")
	}
	got, err := os.ReadFile(filepath.Join(root, "dst", "note.txt"))
	if err != nil {
		t.Fatalf("reading the moved file: %v", err)
	}
	if string(got) != "hello" {
		t.Errorf("moved content = %q, want %q", got, "hello")
	}
}

// TestMoveRequiresAnExistingDestinationDirectory pins the deliberate choice not
// to create the target tree: the UI pastes into a directory the user is looking
// at, so a missing one means the request is wrong.
func TestMoveRequiresAnExistingDestinationDirectory(t *testing.T) {
	m, root, _ := newTwoRootManager(t)
	seedFile(t, filepath.Join(root, "note.txt"), "hello")

	err := m.Move("a", "note.txt", "a", "absent/note.txt")
	if err == nil {
		t.Fatal("moving into a directory that does not exist should fail")
	}
	if !strings.Contains(err.Error(), "目标目录不存在") {
		t.Errorf("error was %q, want it to name the missing destination directory", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "note.txt")); err != nil {
		t.Errorf("a failed move must leave the source alone: %v", err)
	}
}

func TestMoveBetweenRoots(t *testing.T) {
	m, a, b := newTwoRootManager(t)
	seedFile(t, filepath.Join(a, "tree", "deep", "f.txt"), "payload")

	if err := m.Move("a", "tree", "b", "moved"); err != nil {
		t.Fatalf("Move across roots: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(b, "moved", "deep", "f.txt"))
	if err != nil {
		t.Fatalf("reading the moved tree: %v", err)
	}
	if string(got) != "payload" {
		t.Errorf("moved content = %q, want %q", got, "payload")
	}
	if _, err := os.Lstat(filepath.Join(a, "tree")); !os.IsNotExist(err) {
		t.Error("the source tree still exists after a move")
	}
}

// TestCopyTreeFallsBackWithoutRename exercises the copy path directly, which is
// what a cross-filesystem move degrades to. Both temp roots are usually on the
// same device in a test, so rename would otherwise always win.
func TestCopyPreservesTreeAndLeavesSource(t *testing.T) {
	m, a, b := newTwoRootManager(t)
	seedFile(t, filepath.Join(a, "tree", "one.txt"), "1")
	seedFile(t, filepath.Join(a, "tree", "sub", "two.txt"), "2")

	if err := m.Copy("a", "tree", "b", "copied"); err != nil {
		t.Fatalf("Copy: %v", err)
	}
	for rel, want := range map[string]string{
		"copied/one.txt":     "1",
		"copied/sub/two.txt": "2",
	} {
		got, err := os.ReadFile(filepath.Join(b, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("reading %s: %v", rel, err)
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", rel, got, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(a, "tree", "one.txt")); err != nil {
		t.Errorf("Copy must leave the source in place: %v", err)
	}
}

// TestCopyFromReadOnlyRoot: a read-only root is a source you may copy out of,
// not a destination you may write into.
func TestCopyFromReadOnlyRoot(t *testing.T) {
	m, a, _ := newTwoRootManager(t)
	seedFile(t, filepath.Join(a, "f.txt"), "x")

	if err := m.Copy("ro", "f.txt", "b", "f.txt"); err != nil {
		t.Errorf("copying out of a read-only root should be allowed: %v", err)
	}
	if err := m.Copy("a", "f.txt", "ro", "other.txt"); err != ErrReadOnly {
		t.Errorf("copying into a read-only root: got %v, want ErrReadOnly", err)
	}
	if err := m.Move("ro", "f.txt", "b", "moved.txt"); err != ErrReadOnly {
		t.Errorf("moving out of a read-only root: got %v, want ErrReadOnly", err)
	}
}

func TestMoveRefusesDestinationInsideSource(t *testing.T) {
	m, a, _ := newTwoRootManager(t)
	seedFile(t, filepath.Join(a, "dir", "f.txt"), "x")

	if err := m.Move("a", "dir", "a", "dir/inner"); err == nil {
		t.Error("moving a directory into itself should be refused")
	}
	if err := m.Copy("a", "dir", "a", "dir/inner"); err == nil {
		t.Error("copying a directory into itself should be refused")
	}
}

func TestMoveRefusesExistingDestinationAndRoot(t *testing.T) {
	m, a, _ := newTwoRootManager(t)
	seedFile(t, filepath.Join(a, "one.txt"), "1")
	seedFile(t, filepath.Join(a, "two.txt"), "2")

	if err := m.Move("a", "one.txt", "a", "two.txt"); err == nil {
		t.Error("moving onto an existing path should be refused")
	}
	if got, err := os.ReadFile(filepath.Join(a, "two.txt")); err != nil || string(got) != "2" {
		t.Errorf("the existing destination was disturbed: %q, %v", got, err)
	}
	for _, rel := range []string{"", ".", "/"} {
		if err := m.Move("a", rel, "b", "root"); err == nil {
			t.Errorf("Move(%q) should refuse to move the root itself", rel)
		}
	}
}

// TestMoveCannotEscapeViaDestination: the destination goes through the same
// containment check as every other path, so "../" in the target is not a way
// out — it collapses to somewhere inside the root instead.
func TestMoveCannotEscapeViaDestination(t *testing.T) {
	m, a, _ := newTwoRootManager(t)
	seedFile(t, filepath.Join(a, "f.txt"), "x")

	outside := filepath.Join(t.TempDir(), "stolen.txt")
	_ = m.Move("a", "f.txt", "a", "../../"+filepath.Base(outside))

	if _, err := os.Lstat(outside); err == nil {
		t.Fatal("a move escaped its root through the destination path")
	}
	if _, err := os.Lstat(filepath.Join(a, filepath.Base(outside))); err != nil {
		t.Errorf("the traversal should have collapsed to the root, landing at %s: %v",
			filepath.Base(outside), err)
	}
}

func TestCopySymlinkIsRecreatedNotFollowed(t *testing.T) {
	m, a, b := newTwoRootManager(t)
	seedFile(t, filepath.Join(a, "target.txt"), "real")
	if err := os.Symlink("target.txt", filepath.Join(a, "link")); err != nil {
		t.Skipf("symlinks unavailable in this environment: %v", err)
	}

	if err := m.Copy("a", "link", "b", "link"); err != nil {
		t.Fatalf("Copy of a symlink: %v", err)
	}
	info, err := os.Lstat(filepath.Join(b, "link"))
	if err != nil {
		t.Fatalf("Lstat of the copied link: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was dereferenced instead of recreated")
	}
}
