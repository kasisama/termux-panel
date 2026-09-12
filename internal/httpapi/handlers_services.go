package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"termux-panel/internal/config"
	"termux-panel/internal/supervisor"
)

func (s *Server) handleServiceList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"services": s.deps.Super.List()})
}

// serviceRequest is the editable shape of a service. It mirrors config.Service
// rather than reusing it so the YAML tags and the JSON contract can move
// independently, and so an unknown field is rejected by readJSON.
type serviceRequest struct {
	Name        string            `json:"name"`
	Command     string            `json:"command"`
	Dir         string            `json:"dir"`
	Env         map[string]string `json:"env"`
	AutoStart   bool              `json:"autostart"`
	AutoRestart bool              `json:"autorestart"`
	StopSignal  string            `json:"stop_signal"`
}

func (r serviceRequest) toConfig() config.Service {
	return config.Service{
		Name:        r.Name,
		Command:     r.Command,
		Dir:         r.Dir,
		Env:         r.Env,
		AutoStart:   r.AutoStart,
		AutoRestart: r.AutoRestart,
		StopSignal:  r.StopSignal,
	}
}

// serviceError maps the supervisor's sentinel errors onto status codes.
// Everything else is a validation failure from config.Service.Validate.
func serviceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, supervisor.ErrNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, supervisor.ErrExists), errors.Is(err, supervisor.ErrRunning):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, supervisor.ErrNoPersist):
		writeErr(w, http.StatusForbidden, err.Error())
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

func (s *Server) handleServiceCreate(w http.ResponseWriter, r *http.Request) {
	var req serviceRequest
	if !readJSON(w, r, &req) {
		return
	}
	status, err := s.deps.Super.Create(req.toConfig())
	if err != nil {
		serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, status)
}

func (s *Server) handleServiceUpdate(w http.ResponseWriter, r *http.Request) {
	var req serviceRequest
	if !readJSON(w, r, &req) {
		return
	}
	status, err := s.deps.Super.Update(r.PathValue("name"), req.toConfig())
	if err != nil {
		serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleServiceDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.deps.Super.Delete(r.PathValue("name")); err != nil {
		serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleServiceAction(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	proc, ok := s.deps.Super.Get(name)
	if !ok {
		writeErr(w, http.StatusNotFound, "no such service")
		return
	}

	var err error
	switch action := r.PathValue("action"); action {
	case "start":
		err = proc.Start()
	case "stop":
		err = proc.Stop(supervisor.DefaultStopTimeout)
	case "restart":
		err = proc.Restart(supervisor.DefaultStopTimeout)
	default:
		writeErr(w, http.StatusBadRequest, "action must be start, stop or restart")
		return
	}
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, proc.Status())
}

func (s *Server) handleServiceLogs(w http.ResponseWriter, r *http.Request) {
	proc, ok := s.deps.Super.Get(r.PathValue("name"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such service")
		return
	}

	lines := 500
	if raw := r.URL.Query().Get("lines"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 5000 {
			lines = n
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"lines": proc.Logs().Tail(lines)})
}

// handleServiceLogStream tails a service's output over SSE. The recent backlog
// is replayed first so the pane is never empty on open.
func (s *Server) handleServiceLogStream(w http.ResponseWriter, r *http.Request) {
	proc, ok := s.deps.Super.Get(r.PathValue("name"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such service")
		return
	}

	stream, ok := startSSE(w)
	if !ok {
		return
	}

	// Subscribe before replaying the backlog so nothing printed in between is
	// lost; a duplicate line is harmless, a missing one is confusing.
	ch, cancel := proc.Logs().Subscribe()
	defer cancel()

	backlog := proc.Logs().Tail(200)
	var lastSeq int64
	for _, line := range backlog {
		if err := stream.send("line", line); err != nil {
			return
		}
		lastSeq = line.Seq
	}

	ticker := time.NewTicker(sseKeepalive)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case line, open := <-ch:
			if !open {
				return
			}
			if line.Seq <= lastSeq {
				continue // already replayed
			}
			lastSeq = line.Seq
			if err := stream.send("line", line); err != nil {
				return
			}
		case <-ticker.C:
			if err := stream.ping(); err != nil {
				return
			}
		}
	}
}
