package supervisor

import (
	"log"
	"sync"
	"time"

	"termux-panel/internal/config"
)

// DefaultStopTimeout is how long a service gets to exit on its stop signal
// before it is killed.
const DefaultStopTimeout = 10 * time.Second

// Supervisor owns every configured service.
type Supervisor struct {
	mu    sync.RWMutex
	procs map[string]*Process
	order []string
	// persist writes the service list back to the config file. See SetPersist.
	persist func([]config.Service) error
}

// New builds a supervisor from the configured services. Entries missing a name
// or command are skipped with a warning rather than failing startup, so one
// bad stanza cannot keep the panel offline.
func New(services []config.Service) *Supervisor {
	s := &Supervisor{procs: make(map[string]*Process, len(services))}
	for _, svc := range services {
		switch {
		case svc.Name == "":
			log.Printf("supervisor: skipping service with no name")
			continue
		case svc.Command == "":
			log.Printf("supervisor: skipping service %q with no command", svc.Name)
			continue
		}
		if _, exists := s.procs[svc.Name]; exists {
			log.Printf("supervisor: skipping duplicate service %q", svc.Name)
			continue
		}
		s.procs[svc.Name] = newProcess(svc)
		s.order = append(s.order, svc.Name)
	}
	return s
}

// Get looks up a service by name.
func (s *Supervisor) Get(name string) (*Process, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.procs[name]
	return p, ok
}

// List returns every service in configuration order.
func (s *Supervisor) List() []Status {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]Status, 0, len(s.order))
	for _, name := range s.order {
		if p, ok := s.procs[name]; ok {
			out = append(out, p.Status())
		}
	}
	return out
}

// StartAutostart launches every service marked autostart.
func (s *Supervisor) StartAutostart() {
	s.mu.RLock()
	names := append([]string{}, s.order...)
	procs := make(map[string]*Process, len(s.procs))
	for k, v := range s.procs {
		procs[k] = v
	}
	s.mu.RUnlock()

	for _, name := range names {
		p := procs[name]
		if !p.cfg.AutoStart {
			continue
		}
		if err := p.Start(); err != nil {
			log.Printf("supervisor: autostart %q failed: %v", name, err)
		}
	}
}

// StopAll stops every service concurrently and waits for them. Called on
// shutdown so children are not left orphaned when the panel exits.
func (s *Supervisor) StopAll() {
	s.mu.RLock()
	procs := make([]*Process, 0, len(s.procs))
	for _, p := range s.procs {
		procs = append(procs, p)
	}
	s.mu.RUnlock()

	var wg sync.WaitGroup
	for _, p := range procs {
		wg.Add(1)
		go func(p *Process) {
			defer wg.Done()
			if err := p.Stop(DefaultStopTimeout); err != nil {
				log.Printf("supervisor: stopping %q: %v", p.Name(), err)
			}
		}(p)
	}
	wg.Wait()
}
