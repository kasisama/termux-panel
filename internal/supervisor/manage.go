package supervisor

import (
	"errors"
	"slices"

	"termux-panel/internal/config"
)

// Errors returned by the service-list mutators. The HTTP layer maps them onto
// status codes, so they are values rather than formatted strings.
var (
	ErrNotFound  = errors.New("没有这个服务")
	ErrExists    = errors.New("同名服务已存在")
	ErrRunning   = errors.New("服务正在运行或等待重启，请先停止再修改")
	ErrNoPersist = errors.New("没有可写入的配置文件，服务列表是只读的")
)

// SetPersist installs the callback that writes the service list back to disk.
// Until it is set the list cannot be edited: an in-memory-only change would
// vanish on the next restart, which is worse than refusing.
func (s *Supervisor) SetPersist(fn func([]config.Service) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.persist = fn
}

// Configs returns the service definitions in configuration order.
func (s *Supervisor) Configs() []config.Service {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.configsLocked()
}

func (s *Supervisor) configsLocked() []config.Service {
	out := make([]config.Service, 0, len(s.order))
	for _, name := range s.order {
		if p, ok := s.procs[name]; ok {
			out = append(out, p.config())
		}
	}
	return out
}

// Create adds a service, persists the new list, and starts it when it is marked
// autostart — the panel is already running, so "start with the panel" means now.
func (s *Supervisor) Create(svc config.Service) (Status, error) {
	svc.Normalize()
	if err := svc.Validate(); err != nil {
		return Status{}, err
	}

	s.mu.Lock()
	if s.persist == nil {
		s.mu.Unlock()
		return Status{}, ErrNoPersist
	}
	if _, exists := s.procs[svc.Name]; exists {
		s.mu.Unlock()
		return Status{}, ErrExists
	}

	// Persist before mutating, so a config file that cannot be written leaves
	// the running panel untouched instead of diverging from it.
	if err := s.persist(append(s.configsLocked(), svc)); err != nil {
		s.mu.Unlock()
		return Status{}, err
	}

	proc := newProcess(svc)
	s.procs[svc.Name] = proc
	s.order = append(s.order, svc.Name)
	s.mu.Unlock()

	if svc.AutoStart {
		if err := proc.Start(); err != nil {
			// The service exists and is configured; it just would not start.
			// Report the state rather than undoing a successful create.
			return proc.Status(), nil
		}
	}
	return proc.Status(), nil
}

// Update replaces a stopped service's definition, optionally renaming it.
func (s *Supervisor) Update(name string, svc config.Service) (Status, error) {
	svc.Normalize()
	if err := svc.Validate(); err != nil {
		return Status{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.persist == nil {
		return Status{}, ErrNoPersist
	}
	proc, ok := s.procs[name]
	if !ok {
		return Status{}, ErrNotFound
	}
	if svc.Name != name {
		if _, clash := s.procs[svc.Name]; clash {
			return Status{}, ErrExists
		}
	}
	if proc.State() != StateStopped {
		return Status{}, ErrRunning
	}

	next := s.configsLocked()
	index := slices.IndexFunc(next, func(c config.Service) bool { return c.Name == name })
	if index < 0 {
		return Status{}, ErrNotFound
	}
	next[index] = svc
	if err := s.persist(next); err != nil {
		return Status{}, err
	}

	if err := proc.setConfig(svc); err != nil {
		// Lost the race with a start between the check above and here; the
		// config file now leads the running state, so say so plainly.
		return Status{}, err
	}
	if svc.Name != name {
		delete(s.procs, name)
		s.procs[svc.Name] = proc
		if i := slices.Index(s.order, name); i >= 0 {
			s.order[i] = svc.Name
		}
	}
	return proc.Status(), nil
}

// Delete removes a stopped service from the list and from disk.
func (s *Supervisor) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.persist == nil {
		return ErrNoPersist
	}
	proc, ok := s.procs[name]
	if !ok {
		return ErrNotFound
	}
	if proc.State() != StateStopped {
		return ErrRunning
	}

	next := slices.DeleteFunc(s.configsLocked(), func(c config.Service) bool { return c.Name == name })
	if err := s.persist(next); err != nil {
		return err
	}

	delete(s.procs, name)
	s.order = slices.DeleteFunc(s.order, func(n string) bool { return n == name })
	return nil
}
