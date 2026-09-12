package supervisor

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"termux-panel/internal/config"
)

// Status is the JSON view of a service.
type Status struct {
	Name          string            `json:"name"`
	Command       string            `json:"command"`
	Dir           string            `json:"dir"`
	State         State             `json:"state"`
	PID           int               `json:"pid"`
	StartedAt     int64             `json:"started_at"`
	UptimeSeconds int64             `json:"uptime_seconds"`
	Restarts      int               `json:"restarts"`
	LastExit      string            `json:"last_exit,omitempty"`
	AutoStart     bool              `json:"autostart"`
	AutoRestart   bool              `json:"autorestart"`
	StopSignal    string            `json:"stop_signal"`
	Env           map[string]string `json:"env,omitempty"`
}

// Status snapshots the service's current state.
func (p *Process) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()

	out := Status{
		Name:        p.cfg.Name,
		Command:     p.cfg.Command,
		Dir:         p.cfg.Dir,
		State:       p.state,
		Restarts:    p.restarts,
		LastExit:    p.lastExit,
		AutoStart:   p.cfg.AutoStart,
		AutoRestart: p.cfg.AutoRestart,
		StopSignal:  p.cfg.StopSignal,
		Env:         p.cfg.Env,
	}
	if p.state == StateRunning && p.cmd != nil && p.cmd.Process != nil {
		out.PID = p.cmd.Process.Pid
		out.StartedAt = p.startedAt.UnixMilli()
		out.UptimeSeconds = int64(time.Since(p.startedAt).Seconds())
	}
	return out
}

// State reports the lifecycle state on its own, for callers that only need to
// know whether it is safe to reconfigure the service.
func (p *Process) State() State {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// config returns the current definition, for writing the list back to disk.
func (p *Process) config() config.Service {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// setConfig swaps in a new definition. It is refused while the process is live,
// because the running command and the persisted one would then disagree.
func (p *Process) setConfig(svc config.Service) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state != StateStopped {
		return ErrRunning
	}
	p.cfg = svc
	return nil
}

// Stop signals the service's process group and escalates to SIGKILL if it has
// not exited within timeout. Stopping also disables autorestart for this run.
func (p *Process) Stop(timeout time.Duration) error {
	p.mu.Lock()
	p.stopping = true
	p.cancelBackoffLocked()
	if p.state == StateBackoff {
		p.state = StateStopped
	}
	cmd, done := p.cmd, p.done
	signalName := strings.ToUpper(strings.TrimPrefix(p.cfg.StopSignal, "SIG"))
	p.mu.Unlock()

	if cmd == nil || cmd.Process == nil || done == nil {
		return nil
	}
	pid := cmd.Process.Pid

	p.logs.Append("sys", fmt.Sprintf("sending SIG%s to process group %d", signalName, pid))
	if err := signalTree(pid, parseSignal(signalName)); err != nil {
		// ESRCH just means it already went away between the two steps.
		if err != syscall.ESRCH && !os.IsNotExist(err) {
			return err
		}
		return nil
	}

	select {
	case <-done:
		return nil
	case <-time.After(timeout):
		p.logs.Append("sys", "still alive after timeout; sending SIGKILL")
		if err := signalTree(pid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
			return err
		}
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			return fmt.Errorf("service %q did not exit after SIGKILL", p.cfg.Name)
		}
		return nil
	}
}

// Restart stops the service and starts it again.
func (p *Process) Restart(timeout time.Duration) error {
	if err := p.Stop(timeout); err != nil {
		return err
	}
	return p.Start()
}

func (p *Process) cancelBackoffLocked() {
	if p.backoff != nil {
		p.backoff.Stop()
		p.backoff = nil
	}
}

// env layers the service's configured variables over the panel's own
// environment, so PATH and Termux's PREFIX survive.
func (p *Process) env() []string {
	if len(p.cfg.Env) == 0 {
		return os.Environ()
	}
	out := append([]string{}, os.Environ()...)
	for k, v := range p.cfg.Env {
		out = append(out, k+"="+v)
	}
	return out
}

func parseSignal(name string) syscall.Signal {
	switch strings.ToUpper(strings.TrimPrefix(name, "SIG")) {
	case "INT":
		return syscall.SIGINT
	case "HUP":
		return syscall.SIGHUP
	case "QUIT":
		return syscall.SIGQUIT
	case "KILL":
		return syscall.SIGKILL
	default:
		return syscall.SIGTERM
	}
}

// backoffDelay grows 1s, 2s, 4s … capped at a minute.
func backoffDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := time.Second << min(attempt-1, 6)
	return min(delay, time.Minute)
}
