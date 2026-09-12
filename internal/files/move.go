package files

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Move relocates a path, which may land in a different root than it started in.
//
// os.Rename is tried first because it is atomic and instant. It fails across
// filesystems, and on a phone that is the common case rather than the exception:
// the proot rootfs, the shared /sdcard and an external SD card are three
// different mounts. The fallback is a recursive copy followed by a delete, which
// is not atomic — a failure partway leaves both sides present, which is the
// safer of the two ways to be wrong.
func (m *Manager) Move(fromRoot, fromRel, toRoot, toRel string) error {
	from, to, err := m.resolvePair(fromRoot, fromRel, toRoot, toRel, true)
	if err != nil {
		return err
	}

	if renameErr := os.Rename(from, to); renameErr == nil {
		return nil
	} else if err := copyTree(from, to); err != nil {
		return fmt.Errorf("%w（直接改名失败：%v）", err, renameErr)
	}
	if err := os.RemoveAll(from); err != nil {
		return fmt.Errorf("已复制到目标，但删除源失败：%w", err)
	}
	return nil
}

// Copy duplicates a path. The source only has to be readable, so a read-only
// root can be copied out of.
func (m *Manager) Copy(fromRoot, fromRel, toRoot, toRel string) error {
	from, to, err := m.resolvePair(fromRoot, fromRel, toRoot, toRel, false)
	if err != nil {
		return err
	}
	return copyTree(from, to)
}

// resolvePair validates both ends of a move or copy. writableSource is set for a
// move, which removes the source and therefore needs the same permission a
// delete would.
//
// The destination's parent must already exist: this API is driven by a paste
// into the directory the user is looking at, so a missing parent is a mistake
// worth reporting rather than a tree to create silently.
func (m *Manager) resolvePair(fromRoot, fromRel, toRoot, toRel string, writableSource bool) (string, string, error) {
	from, srcRoot, err := m.resolveLink(fromRoot, fromRel)
	if err != nil {
		return "", "", err
	}
	if writableSource && !srcRoot.write {
		return "", "", ErrReadOnly
	}

	to, dstRoot, err := m.resolveLink(toRoot, toRel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", errors.New("目标目录不存在")
		}
		return "", "", err
	}
	if !dstRoot.write {
		return "", "", ErrReadOnly
	}

	if from == srcRoot.real {
		return "", "", errors.New("不能移动或复制根目录本身")
	}
	info, err := os.Lstat(from)
	if err != nil {
		return "", "", err
	}
	if from == to {
		return "", "", errors.New("源和目标是同一个路径")
	}
	// A directory copied into itself would recurse forever; catching it here
	// also covers "move /a into /a/b", which rename would otherwise fail
	// obscurely with EINVAL.
	if info.IsDir() && within(from, to) {
		return "", "", errors.New("不能把目录移动或复制到它自己里面")
	}
	if _, err := os.Lstat(to); err == nil {
		return "", "", errors.New("目标已存在")
	}
	return from, to, nil
}

// copyTree copies a file, symlink or directory tree. Anything else — a socket,
// fifo or device node — is skipped: it cannot be meaningfully duplicated, and
// aborting a whole directory copy over one is worse than omitting it.
func copyTree(from, to string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}

	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(from)
		if err != nil {
			return err
		}
		// The link is recreated verbatim rather than followed. It is only ever
		// resolved later through resolve(), which refuses one that leaves the
		// root, so copying it cannot widen what the panel can reach.
		return os.Symlink(target, to)

	case info.IsDir():
		if err := os.MkdirAll(to, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := copyTree(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())); err != nil {
				return err
			}
		}
		return os.Chtimes(to, info.ModTime(), info.ModTime())

	case info.Mode().IsRegular():
		return copyFile(from, to, info)

	default:
		return nil
	}
}

func copyFile(from, to string, info os.FileInfo) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()

	// O_EXCL: the destination was checked for absence, but between then and now
	// is a window, and clobbering a file the user did not name is unacceptable.
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(to) // a truncated copy is worse than none
		return err
	}
	if err := dst.Close(); err != nil {
		os.Remove(to)
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}
