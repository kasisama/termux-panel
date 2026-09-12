package files

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// SafeRel turns an archive member name or an upload part filename into a
// relative path safe to join under a root. It returns ok=false when the name is
// absolute or contains a ".." segment, which is how an archive would try to
// write outside the directory the user targeted. Trailing slashes and empty
// segments are tolerated (a directory entry ends in "/"); a name that resolves
// to nothing, or to the root itself, is rejected.
func SafeRel(name string) (string, bool) {
	name = strings.ReplaceAll(name, "\\", "/")
	if path.IsAbs(name) {
		return "", false
	}
	// Reject any ".." before normalisation: Clean would collapse it against the
	// anchor and silently relocate the entry inside the root instead of refusing.
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return "", false
		}
	}
	cleaned := path.Clean("/" + name)
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "" || cleaned == "." {
		return "", false
	}
	return cleaned, true
}

// ArchiveKind reports which archive format a file name denotes, using stdlib
// decoders only. "unknown" means the panel cannot extract it (e.g. .xz, .7z,
// .rar) — the caller surfaces that to the user rather than attempting a decode.
func ArchiveKind(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".tar"):
		return "tar"
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return "targz"
	case strings.HasSuffix(lower, ".tar.bz2"), strings.HasSuffix(lower, ".tbz2"), strings.HasSuffix(lower, ".tbz"):
		return "tarbz2"
	case strings.HasSuffix(lower, ".zip"):
		return "zip"
	case strings.HasSuffix(lower, ".gz"):
		return "gz"
	case strings.HasSuffix(lower, ".bz2"):
		return "bz2"
	}
	return "unknown"
}

// ExtractArchive decompresses r — whose base name is given by name — into
// destDir (relative to root). destDir may be empty, meaning the root itself.
// Every entry is validated through resolveWritable, so nothing can be written
// outside the root even if the archive names a parent directory or a symlink
// pointing out of it.
func (m *Manager) ExtractArchive(rootName, destDir, name string, r io.Reader) error {
	kind := ArchiveKind(name)
	if kind == "unknown" {
		what := filepath.Ext(name)
		if what == "" {
			what = name
		}
		return fmt.Errorf("unsupported archive type: %s", what)
	}

	// The destination may be a directory the user has not created yet — the
	// extract dialog lets them type any path inside the root.
	dest, _, err := m.resolveWritableCreate(rootName, destDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}

	switch kind {
	case "tar":
		return m.extractTar(r, rootName, destDir)
	case "targz":
		gz, err := gzip.NewReader(r)
		if err != nil {
			return err
		}
		defer gz.Close()
		return m.extractTar(gz, rootName, destDir)
	case "tarbz2":
		return m.extractTar(bzip2.NewReader(r), rootName, destDir)
	case "zip":
		return m.extractZip(r, rootName, destDir)
	case "gz", "bz2":
		return m.extractSingle(r, rootName, destDir, name, kind)
	}
	return nil
}

// resolveEntry resolves one archive member to its real on-disk path, creating
// the parent directory first. The member name has passed SafeRel, so it carries
// no ".." and is not absolute; resolveWritableCreate resolves and checks every
// ancestor that exists, so a deep entry with no directory entry of its own is
// still contained.
func (m *Manager) resolveEntry(rootName, destDir, rel string) (string, error) {
	target, _, err := m.resolveWritableCreate(rootName, path.Join(destDir, rel))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	return target, nil
}

func (m *Manager) extractTar(r io.Reader, rootName, destDir string) error {
	// Captured once so a symlink's target can be containment-checked.
	_, rootObj, err := m.resolveWritableCreate(rootName, destDir)
	if err != nil {
		return err
	}

	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}

		rel, ok := SafeRel(hdr.Name)
		if !ok {
			return ErrOutsideRoot
		}
		target, err := m.resolveEntry(rootName, destDir, rel)
		if err != nil {
			return err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, hdr.FileInfo().Mode().Perm()); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := writeStream(target, tr, hdr.FileInfo().Mode().Perm()); err != nil {
				return err
			}
		case tar.TypeSymlink:
			// Only materialise the link if it would stay inside the root.
			effective := filepath.Join(filepath.Dir(target), hdr.Linkname)
			if !within(rootObj.real, effective) {
				return ErrOutsideRoot
			}
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		default:
			// Skip fifos, device nodes and hardlinks: they cannot be duplicated
			// meaningfully and aborting a whole extraction over one is worse.
		}
	}
}

func (m *Manager) extractZip(r io.Reader, rootName, destDir string) error {
	dest, _, err := m.resolveWritableCreate(rootName, destDir)
	if err != nil {
		return err
	}

	// The zip central directory sits at the end of the file, so the reader needs
	// random access. Spool the upload into a temp file next to where it will be
	// extracted — never the whole archive into memory, which matters on a device
	// sharing RAM with Android.
	tmp, err := os.CreateTemp(dest, ".panel-extract-*")
	if err != nil {
		return err
	}
	defer func() {
		tmp.Close()
		os.Remove(tmp.Name())
	}()
	if _, err := io.Copy(tmp, r); err != nil {
		return err
	}
	fi, err := tmp.Stat()
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(tmp, fi.Size())
	if err != nil {
		return err
	}

	for _, f := range zr.File {
		rel, ok := SafeRel(f.Name)
		if !ok {
			return ErrOutsideRoot
		}
		target, err := m.resolveEntry(rootName, destDir, rel)
		if err != nil {
			return err
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, f.Mode().Perm()); err != nil {
				return err
			}
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		if err := writeStream(target, rc, f.Mode().Perm()); err != nil {
			rc.Close()
			return err
		}
		rc.Close()
	}
	return nil
}

// extractSingle handles a bare .gz / .bz2 that wraps one file rather than a tar
// stream: the decompressed name drops the compression suffix.
func (m *Manager) extractSingle(r io.Reader, rootName, destDir, name, kind string) error {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if base == "" {
		base = "out"
	}
	base = filepath.Base(base) // drop any stray directory component

	target, _, err := m.resolveWritableCreate(rootName, path.Join(destDir, base))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}

	var rc io.Reader = r
	if kind == "gz" {
		gz, err := gzip.NewReader(r)
		if err != nil {
			return err
		}
		defer gz.Close()
		rc = gz
	} else {
		rc = bzip2.NewReader(r)
	}

	return writeStream(target, rc, 0o644)
}

// writeStream copies a reader to a freshly created file with the given mode.
func writeStream(target string, r io.Reader, mode os.FileMode) error {
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		os.Remove(target)
		return err
	}
	return f.Close()
}
