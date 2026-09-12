package httpapi

import (
	"errors"
	"net/http"
	"os"

	"termux-panel/internal/files"
)

// fileError maps filesystem failures onto status codes, keeping containment
// violations distinguishable from ordinary missing files.
func fileError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, files.ErrNoSuchRoot):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, files.ErrOutsideRoot):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, files.ErrReadOnly):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, os.ErrNotExist):
		writeErr(w, http.StatusNotFound, "no such file or directory")
	case errors.Is(err, os.ErrPermission):
		writeErr(w, http.StatusForbidden, "permission denied")
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

func (s *Server) handleFileRoots(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"roots": s.deps.Files.Roots()})
}

func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	entries, err := s.deps.Files.List(q.Get("root"), q.Get("path"))
	if err != nil {
		fileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"root":    q.Get("root"),
		"path":    q.Get("path"),
		"entries": entries,
	})
}

func (s *Server) handleFileRead(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	data, err := s.deps.Files.Read(q.Get("root"), q.Get("path"))
	if err != nil {
		fileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"content": string(data)})
}

func (s *Server) handleFileWrite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root    string `json:"root"`
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.deps.Files.Write(req.Root, req.Path, []byte(req.Content)); err != nil {
		fileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFileMkdir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root string `json:"root"`
		Path string `json:"path"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.deps.Files.Mkdir(req.Root, req.Path); err != nil {
		fileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFileRename(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root string `json:"root"`
		From string `json:"from"`
		To   string `json:"to"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.deps.Files.Rename(req.Root, req.From, req.To); err != nil {
		fileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root      string `json:"root"`
		Path      string `json:"path"`
		Recursive bool   `json:"recursive"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.deps.Files.Remove(req.Root, req.Path, req.Recursive); err != nil {
		fileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// transferRequest is the body of move and copy. Both ends name a root, so an
// entry can be moved between roots — /root and /sdcard are separate mounts on a
// phone, which is exactly the case a single-root API could not express.
type transferRequest struct {
	FromRoot string `json:"from_root"`
	From     string `json:"from"`
	ToRoot   string `json:"to_root"`
	To       string `json:"to"`
}

func (s *Server) handleFileMove(w http.ResponseWriter, r *http.Request) {
	var req transferRequest
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.deps.Files.Move(req.FromRoot, req.From, req.ToRoot, req.To); err != nil {
		fileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFileCopy(w http.ResponseWriter, r *http.Request) {
	var req transferRequest
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.deps.Files.Copy(req.FromRoot, req.From, req.ToRoot, req.To); err != nil {
		fileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
