package files

import (
	"errors"
	"os"
	"path/filepath"
)

// Mkdir creates a directory, including any missing parents inside the root.
func (m *Manager) Mkdir(rootName, rel string) error {
	target, _, err := m.resolveWritable(rootName, rel)
	if err != nil {
		return err
	}
	return os.MkdirAll(target, 0o755)
}

// Remove deletes a file, or a directory when recursive is set. Deleting a root
// itself is refused: an empty-path request would otherwise wipe the tree.
func (m *Manager) Remove(rootName, rel string, recursive bool) error {
	target, r, err := m.resolveWritable(rootName, rel)
	if err != nil {
		return err
	}
	if target == r.real {
		return errors.New("refusing to delete the root itself")
	}

	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if info.IsDir() && !recursive {
		return errors.New("directory is not empty; pass recursive to delete it")
	}
	if info.IsDir() {
		return os.RemoveAll(target)
	}
	return os.Remove(target)
}

// Rename moves a path within a single root. Both sides are resolved through the
// same containment check, so a move cannot be used to write outside the root.
func (m *Manager) Rename(rootName, fromRel, toRel string) error {
	from, r, err := m.resolveWritable(rootName, fromRel)
	if err != nil {
		return err
	}
	to, _, err := m.resolveWritable(rootName, toRel)
	if err != nil {
		return err
	}
	if from == r.real {
		return errors.New("refusing to move the root itself")
	}
	if _, err := os.Lstat(from); err != nil {
		return err
	}
	if _, err := os.Lstat(to); err == nil {
		return errors.New("destination already exists")
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return os.Rename(from, to)
}
