package files

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// MaxEditableBytes caps in-browser file editing. Larger files are still
// downloadable; they are just not loaded into the editor.
const MaxEditableBytes = 2 * 1024 * 1024

// Entry is one directory member.
type Entry struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Mode      string `json:"mode"`
	IsDir     bool   `json:"is_dir"`
	IsSymlink bool   `json:"is_symlink"`
	ModTime   int64  `json:"mod_time"`
}

// List returns the contents of a directory, directories first then names.
func (m *Manager) List(rootName, rel string) ([]Entry, error) {
	target, _, err := m.resolve(rootName, rel)
	if err != nil {
		return nil, err
	}
	dirents, err := os.ReadDir(target)
	if err != nil {
		return nil, err
	}

	out := make([]Entry, 0, len(dirents))
	for _, de := range dirents {
		info, err := de.Info()
		if err != nil {
			continue // vanished between readdir and stat
		}
		out = append(out, Entry{
			Name:      de.Name(),
			Size:      info.Size(),
			Mode:      info.Mode().Perm().String(),
			IsDir:     de.IsDir(),
			IsSymlink: info.Mode()&os.ModeSymlink != 0,
			ModTime:   info.ModTime().UnixMilli(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Read returns a file's contents for editing, refusing directories and
// anything above MaxEditableBytes.
func (m *Manager) Read(rootName, rel string) ([]byte, error) {
	target, _, err := m.resolve(rootName, rel)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, errors.New("path is a directory")
	}
	if info.Size() > MaxEditableBytes {
		return nil, errors.New("file is too large to edit in the browser")
	}
	return os.ReadFile(target)
}

// Write replaces a file's contents. The write goes to a temporary file in the
// same directory and is then renamed, so an interrupted save cannot leave a
// truncated config behind.
func (m *Manager) Write(rootName, rel string, data []byte) error {
	target, _, err := m.resolveWritable(rootName, rel)
	if err != nil {
		return err
	}

	mode := os.FileMode(0o644)
	if info, err := os.Stat(target); err == nil {
		if info.IsDir() {
			return errors.New("path is a directory")
		}
		mode = info.Mode().Perm()
	}

	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".panel-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op once the rename succeeds

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, target)
}

// Upload streams r into the named file, creating any missing parent directories
// inside the root. A folder selection in the browser arrives as one part per
// file whose name carries the relative path ("folder/sub/a.txt"), so the tree
// has to be created on the way in.
func (m *Manager) Upload(rootName, rel string, r io.Reader) error {
	target, _, err := m.resolveWritableCreate(rootName, rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(f, r); err != nil {
		return err
	}
	return f.Sync()
}

// Open returns a readable handle for download.
func (m *Manager) Open(rootName, rel string) (*os.File, os.FileInfo, error) {
	target, _, err := m.resolve(rootName, rel)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(target)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if info.IsDir() {
		f.Close()
		return nil, nil, errors.New("path is a directory")
	}
	return f, info, nil
}
