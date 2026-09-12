package supervisor

import (
	"bufio"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"

	"termux-panel/internal/config"
)

// State is a service's lifecycle state.
type State string

const (
	StateStopped State = "stopped"
	StateRunning State = "running"
	StateBackoff State = "backoff"
)

// Process supervises one configured service.
type Process struct {
	cfg  config.Service
	logs *LogBuffer

	mu        sync.Mutex
	cmd       *exec.Cmd
	state     State
	startedAt time.Time
	restarts  int
	lastExit  string
	stopping  bool
	done      chan struct{}
	backoff   *time.Timer
	// generation rises on every start so a wait goroutine belonging to an
	// earlier run cannot overwrite the state of a newer one.
	generation int
}

func newProcess(svc config.Service) *Process {
	return &Process{
		cfg:   svc,
		logs:  NewLogBuffer(2000, 256*1024),
		state: StateStopped,
	}
}

// Name is the service's configured name.
func (p *Process) Name() string { return p.cfg.Name }

// Logs exposes the captured output buffer.
func (p *Process) Logs() *LogBuffer { return p.logs }

// Start launches the service if it is not already running.
func (p *Process) Start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.startLocked()
}

func (p *Process) startLocked() error {
	if p.state == StateRunning {
		return fmt.Errorf("service %q is already running", p.cfg.Name)
	}
	p.cancelBackoffLocked()
	p.stopping = false

	// Services are shell strings so pipes and redirections in the config
	// behave the way an operator expects.
	cmd := exec.Command("/bin/sh", "-c", p.cfg.Command)
	cmd.Dir = p.cfg.Dir
	cmd.Env = p.env()
	cmd.SysProcAttr = newSysProcAttr()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}

	if err := cmd.Start(); err != nil {
		p.lastExit = err.Error()
		p.state = StateStopped
		p.logs.Append("sys", "start failed: "+err.Error())
		return err
	}

	p.generation++
	p.cmd = cmd
	p.state = StateRunning
	p.startedAt = time.Now()
	p.lastExit = ""
	p.done = make(chan struct{})
	p.logs.Append("sys", fmt.Sprintf("started (pid %d): %s", cmd.Process.Pid, p.cfg.Command))

	// Wait must not run until both pipes are drained, so the reaper waits on
	// the pumps first.
	var pumps sync.WaitGroup
	pumps.Add(2)
	go p.pump(&pumps, stdout, "out")
	go p.pump(&pumps, stderr, "err")
	go p.reap(cmd, p.generation, p.done, &pumps)
	return nil
}

func (p *Process) pump(wg *sync.WaitGroup, r io.Reader, stream string) {
	defer wg.Done()
	sc := bufio.NewScanner(r)
	// Cap the token size so one runaway line cannot balloon the buffer; the
	// log buffer truncates at 8 KiB anyway.
	sc.Buffer(make([]byte, 0, 8*1024), 64*1024)
	for sc.Scan() {
		p.logs.Append(stream, sc.Text())
	}
}

func (p *Process) reap(cmd *exec.Cmd, gen int, done chan struct{}, pumps *sync.WaitGroup) {
	pumps.Wait()
	waitErr := cmd.Wait()
	close(done)

	p.mu.Lock()
	defer p.mu.Unlock()
	if gen != p.generation {
		return // a newer run has taken over
	}

	reason := "exited cleanly"
	if waitErr != nil {
		reason = waitErr.Error()
	}
	p.cmd = nil
	p.lastExit = reason
	p.logs.Append("sys", "exited: "+reason)

	if p.stopping || !p.cfg.AutoRestart {
		p.state = StateStopped
		return
	}
	// A run that lasted a while is evidence of health, not of a crash loop.
	if time.Since(p.startedAt) > time.Minute {
		p.restarts = 0
	}
	p.restarts++
	delay := backoffDelay(p.restarts)
	p.state = StateBackoff
	p.logs.Append("sys", fmt.Sprintf("restarting in %s (attempt %d)", delay, p.restarts))
	p.backoff = time.AfterFunc(delay, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.state == StateBackoff && !p.stopping {
			_ = p.startLocked()
		}
	})
}
