// Package files backs the panel's file manager.
//
// Path containment is the whole point of this package. Every request names a
// configured root plus a relative path, and no operation is allowed to touch
// anything outside that root — including via a symlink that points out of it.
package files

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

	"termux-panel/internal/config"
)

// ErrOutsideRoot is returned when a resolved path escapes its root.
var ErrOutsideRoot = errors.New("path escapes its configured root")

// ErrReadOnly is returned for a mutation against a read-only root.
var ErrReadOnly = errors.New("this root is mounted read-only")

// ErrNoSuchRoot is returned for an unknown root name.
var ErrNoSuchRoot = errors.New("no such root")

type root struct {
	name  string
	real  string // absolute, symlink-free
	write bool
}

// Manager exposes a fixed set of roots.
type Manager struct {
	roots []root
}

// RootInfo describes a root to the client.
type RootInfo struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Write bool   `json:"write"`
}

// New resolves each configured root once at startup. A root that cannot be
// resolved is dropped rather than failing startup, so a stale config entry
// does not keep the panel offline.
func New(cfg []config.FileRoot) (*Manager, error) {
	m := &Manager{}
	for _, fr := range cfg {
		if fr.Name == "" || fr.Path == "" {
			continue
		}
		real, err := filepath.EvalSymlinks(fr.Path)
		if err != nil {
			continue
		}
		abs, err := filepath.Abs(real)
		if err != nil {
			continue
		}
		m.roots = append(m.roots, root{name: fr.Name, real: abs, write: fr.Write})
	}
	if len(m.roots) == 0 {
		return nil, errors.New("no usable file roots configured")
	}
	return m, nil
}

// Roots lists the configured roots.
func (m *Manager) Roots() []RootInfo {
	out := make([]RootInfo, 0, len(m.roots))
	for _, r := range m.roots {
		out = append(out, RootInfo{Name: r.name, Path: r.real, Write: r.write})
	}
	return out
}

func (m *Manager) lookup(name string) (root, bool) {
	for _, r := range m.roots {
		if r.name == name {
			return r, true
		}
	}
	return root{}, false
}

// resolve turns (rootName, rel) into a real filesystem path, guaranteeing the
// result lies inside the root. It returns the resolved path and the root.
//
// Two layers of defence: textual normalisation anchored at "/" so Clean
// collapses every "..", then symlink resolution plus a containment check so a
// link inside the root cannot point out of it.
func (m *Manager) resolve(rootName, rel string) (string, root, error) {
	r, ok := m.lookup(rootName)
	if !ok {
		return "", root{}, ErrNoSuchRoot
	}

	clean := path.Clean("/" + strings.ReplaceAll(rel, `\`, "/"))
	target := filepath.Join(r.real, filepath.FromSlash(clean))

	resolved, err := resolveMaybeMissing(target)
	if err != nil {
		return "", root{}, err
	}
	if !within(r.real, resolved) {
		return "", root{}, ErrOutsideRoot
	}
	return resolved, r, nil
}

// resolveWritable is resolve plus the read-only check.
func (m *Manager) resolveWritable(rootName, rel string) (string, root, error) {
	resolved, r, err := m.resolve(rootName, rel)
	if err != nil {
		return "", root{}, err
	}
	if !r.write {
		return "", root{}, ErrReadOnly
	}
	return resolved, r, nil
}

// resolveLink is resolve for an operation that must act on a symlink itself
// rather than on what it points at — moving or copying one should relocate the
// link, not its target.
//
// Only the final element is left unresolved. The parent is resolved and
// containment-checked exactly as in resolve, so the result is still inside the
// root; a link there is then read with Readlink and recreated verbatim, never
// followed, so leaving it unresolved cannot widen what is reachable.
func (m *Manager) resolveLink(rootName, rel string) (string, root, error) {
	r, ok := m.lookup(rootName)
	if !ok {
		return "", root{}, ErrNoSuchRoot
	}

	clean := path.Clean("/" + strings.ReplaceAll(rel, `\`, "/"))
	if clean == "/" {
		// The root itself has no final element to leave alone. Callers that must
		// refuse it compare against root.real.
		return r.real, r, nil
	}

	parent, base := filepath.Split(filepath.Join(r.real, filepath.FromSlash(clean)))
	realParent, err := filepath.EvalSymlinks(filepath.Clean(parent))
	if err != nil {
		return "", root{}, err
	}
	resolved := filepath.Join(realParent, base)
	if !within(r.real, resolved) {
		return "", root{}, ErrOutsideRoot
	}
	return resolved, r, nil
}

// resolveCreate is resolve for a path whose parent directories may not exist
// yet — a folder upload, or an archive entry several levels deep. resolve only
// tolerates a missing final element, because everything else it serves acts on
// something already there.
//
// Containment still holds. Each existing ancestor is symlink-resolved and
// checked, so a link partway down cannot redirect the walk out of the root; the
// missing tail is plain text that Clean has already stripped every ".." from, so
// appending it cannot escape either. A dangling symlink is refused rather than
// treated as missing, for the same reason as in resolveMaybeMissing.
func (m *Manager) resolveCreate(rootName, rel string) (string, root, error) {
	r, ok := m.lookup(rootName)
	if !ok {
		return "", root{}, ErrNoSuchRoot
	}

	clean := path.Clean("/" + strings.ReplaceAll(rel, `\`, "/"))
	segments := strings.Split(strings.TrimPrefix(clean, "/"), "/")

	current := r.real
	for i, seg := range segments {
		if seg == "" || seg == "." {
			continue
		}
		next := filepath.Join(current, seg)

		resolved, err := filepath.EvalSymlinks(next)
		if err != nil {
			if info, lerr := os.Lstat(next); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
				return "", root{}, ErrOutsideRoot
			}
			// This segment does not exist, so neither does anything below it.
			target := filepath.Join(append([]string{current}, segments[i:]...)...)
			if !within(r.real, target) {
				return "", root{}, ErrOutsideRoot
			}
			return target, r, nil
		}
		if !within(r.real, resolved) {
			return "", root{}, ErrOutsideRoot
		}
		current = resolved
	}
	return current, r, nil
}

// resolveWritableCreate is resolveCreate plus the read-only check.
func (m *Manager) resolveWritableCreate(rootName, rel string) (string, root, error) {
	resolved, r, err := m.resolveCreate(rootName, rel)
	if err != nil {
		return "", root{}, err
	}
	if !r.write {
		return "", root{}, ErrReadOnly
	}
	return resolved, r, nil
}

// resolveMaybeMissing resolves symlinks for a path that may not exist yet: the
// parent is resolved and the final element re-attached, so creating a file
// still gets a fully-resolved parent directory.
func resolveMaybeMissing(target string) (string, error) {
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		return resolved, nil
	}

	// A dangling symlink resolves nowhere; writing through it would land at an
	// unchecked location, so refuse instead of guessing.
	if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", ErrOutsideRoot
	}

	parent, base := filepath.Split(target)
	realParent, err := filepath.EvalSymlinks(filepath.Clean(parent))
	if err != nil {
		return "", err
	}
	return filepath.Join(realParent, base), nil
}

// within reports whether p is root or lives beneath it.
func within(root, p string) bool {
	if p == root {
		return true
	}
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
