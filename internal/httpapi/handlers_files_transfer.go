package httpapi

import (
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"path/filepath"

	"termux-panel/internal/files"
)

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f, info, err := s.deps.Files.Open(q.Get("root"), q.Get("path"))
	if err != nil {
		fileError(w, err)
		return
	}
	defer f.Close()

	name := filepath.Base(info.Name())
	// FormatMediaType handles quoting and non-ASCII names correctly.
	w.Header().Set("Content-Disposition",
		mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// handleFileUpload streams multipart parts straight to disk. MultipartReader is
// used rather than ParseMultipartForm so a large upload is never buffered whole
// in memory — which matters on a device sharing RAM with Android.
//
// A part whose filename carries a directory component (a folder selected in the
// browser) keeps that relative structure: "folder/sub/a.txt" lands at
// <dir>/folder/sub/a.txt. The root containment check in the files package is the
// real guard; SafeRel just keeps the intent obvious and rejects ".." segments.
func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	reader, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "expected a multipart body: "+err.Error())
		return
	}

	q := r.URL.Query()
	root, dir := q.Get("root"), q.Get("path")

	var written []string
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		name := partFilename(part)
		if name == "" {
			part.Close()
			continue // a plain form field, not a file
		}

		rel, ok := files.SafeRel(name)
		if !ok {
			part.Close()
			writeErr(w, http.StatusBadRequest, "invalid file name")
			return
		}

		err = s.deps.Files.Upload(root, path.Join(dir, rel), part)
		part.Close()
		if err != nil {
			fileError(w, err)
			return
		}
		written = append(written, rel)
	}

	if len(written) == 0 {
		writeErr(w, http.StatusBadRequest, "no files in request")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"uploaded": written})
}

// partFilename returns the filename exactly as the client sent it.
// multipart.Part.FileName applies filepath.Base, per RFC 7578's instruction to
// ignore directory information — the right default for a server that joins the
// name straight onto a path, but it also discards the structure a folder upload
// exists to preserve. Keeping the raw value is safe here because files.SafeRel
// rejects absolute paths and "..", and the files package then resolves and
// containment-checks every ancestor.
func partFilename(part *multipart.Part) string {
	_, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
	if err != nil {
		return part.FileName()
	}
	if name := params["filename"]; name != "" {
		return name
	}
	return part.FileName()
}

// handleFileExtract decompresses an archive already on disk. The destination
// defaults to the archive's own directory, which is what the file manager shows
// when the user leaves the path blank.
func (s *Server) handleFileExtract(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root string `json:"root"`
		Path string `json:"path"`
		Dest string `json:"dest"`
	}
	if !readJSON(w, r, &req) {
		return
	}

	// Open refuses a directory, so reaching ExtractArchive means a real file.
	f, _, err := s.deps.Files.Open(req.Root, req.Path)
	if err != nil {
		fileError(w, err)
		return
	}
	defer f.Close()

	dest := req.Dest
	if dest == "" {
		dest = path.Dir(req.Path)
	}
	if err := s.deps.Files.ExtractArchive(req.Root, dest, path.Base(req.Path), f); err != nil {
		fileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
