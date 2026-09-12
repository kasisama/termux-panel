// Package term serves an interactive shell over a WebSocket.
//
// Wire protocol, chosen to keep xterm.js simple: binary frames carry raw
// terminal bytes in both directions, text frames carry a small JSON control
// envelope (currently only resize).
package term

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"
)

// MaxSessions bounds concurrent terminals. Each one holds a shell, a pty and
// two buffers; on a phone that budget is worth capping explicitly.
const MaxSessions = 4

const readChunk = 8 * 1024

type control struct {
	Type string `json:"type"`
	Rows uint16 `json:"rows"`
	Cols uint16 `json:"cols"`
}

// Handler upgrades requests to a shell session.
type Handler struct {
	shell  string
	rows   uint16
	cols   uint16
	active atomic.Int32
}

// NewHandler builds a terminal handler for the configured shell and default
// window size.
func NewHandler(shell string, rows, cols int) *Handler {
	if shell == "" {
		shell = "/bin/sh"
	}
	if rows <= 0 || rows > 1000 {
		rows = 24
	}
	if cols <= 0 || cols > 1000 {
		cols = 80
	}
	return &Handler{shell: shell, rows: uint16(rows), cols: uint16(cols)}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.active.Load() >= MaxSessions {
		http.Error(w, "too many terminal sessions", http.StatusTooManyRequests)
		return
	}

	// AcceptOptions with no OriginPatterns means same-origin only, which is the
	// behaviour we want for a shell endpoint.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		return // Accept already wrote the error
	}
	defer conn.CloseNow()

	h.active.Add(1)
	defer h.active.Add(-1)

	if err := h.run(r.Context(), conn); err != nil && !isNormalClose(err) {
		log.Printf("term: session ended: %v", err)
	}
}

func (h *Handler) run(ctx context.Context, conn *websocket.Conn) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := exec.Command(h.shell, "-l")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: h.rows, Cols: h.cols})
	if err != nil {
		conn.Close(websocket.StatusInternalError, "cannot start shell")
		return err
	}
	defer func() {
		ptmx.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	// pty -> websocket. Only this goroutine writes to conn; coder/websocket
	// forbids concurrent writes.
	go func() {
		defer cancel()
		buf := make([]byte, readChunk)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
				werr := conn.Write(wctx, websocket.MessageBinary, buf[:n])
				wcancel()
				if werr != nil {
					return
				}
			}
			if err != nil {
				return // shell exited or pty closed
			}
		}
	}()

	// websocket -> pty
	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		switch typ {
		case websocket.MessageBinary:
			if _, err := ptmx.Write(data); err != nil {
				return err
			}
		case websocket.MessageText:
			var msg control
			if err := json.Unmarshal(data, &msg); err != nil {
				continue // ignore malformed control frames
			}
			if msg.Type == "resize" && msg.Rows > 0 && msg.Cols > 0 {
				_ = pty.Setsize(ptmx, &pty.Winsize{Rows: msg.Rows, Cols: msg.Cols})
			}
		}
	}
}

func isNormalClose(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
		return true
	}
	switch websocket.CloseStatus(err) {
	case websocket.StatusNormalClosure, websocket.StatusGoingAway, websocket.StatusNoStatusRcvd:
		return true
	}
	return false
}
