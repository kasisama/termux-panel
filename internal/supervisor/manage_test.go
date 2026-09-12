package supervisor

import (
	"errors"
	"testing"

	"termux-panel/internal/config"
)

// newManaged returns a supervisor whose persistence is captured in memory, plus
// a pointer to the last list it was asked to save. The whole point of the
// mutators is that the config file and the running set stay in agreement, so
// every test here asserts on both.
func newManaged(t *testing.T, initial ...config.Service) (*Supervisor, *[]config.Service) {
	t.Helper()
	s := New(initial)
	saved := new([]config.Service)
	s.SetPersist(func(list []config.Service) error {
		*saved = list
		return nil
	})
	return s, saved
}

func names(list []config.Service) []string {
	out := make([]string, len(list))
	for i, svc := range list {
		out[i] = svc.Name
	}
	return out
}

func TestCreateAddsAndPersists(t *testing.T) {
	s, saved := newManaged(t)

	status, err := s.Create(config.Service{Name: "web", Command: "sleep 60"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if status.Name != "web" || status.State != StateStopped {
		t.Errorf("new service status = %+v, want a stopped service named web", status)
	}
	// Normalize must have filled the default, or a later Stop would send no signal.
	if status.StopSignal != "TERM" {
		t.Errorf("stop signal = %q, want TERM by default", status.StopSignal)
	}
	if got := names(*saved); len(got) != 1 || got[0] != "web" {
		t.Errorf("persisted %v, want [web]", got)
	}
	if got := s.List(); len(got) != 1 || got[0].Name != "web" {
		t.Errorf("List returned %d services, want just web", len(got))
	}
}

func TestCreateRejectsDuplicateName(t *testing.T) {
	s, _ := newManaged(t, config.Service{Name: "web", Command: "sleep 60"})

	if _, err := s.Create(config.Service{Name: "web", Command: "other"}); !errors.Is(err, ErrExists) {
		t.Errorf("got %v, want ErrExists", err)
	}
}

func TestCreateRejectsInvalidDefinitions(t *testing.T) {
	s, saved := newManaged(t)

	cases := map[string]config.Service{
		"no name":                  {Command: "sleep 60"},
		"no command":               {Name: "web"},
		"name with a slash":        {Name: "a/b", Command: "sleep 60"},
		"name with a space":        {Name: "my svc", Command: "sleep 60"},
		"name starting with a dot": {Name: ".hidden", Command: "sleep 60"},
		"relative dir":             {Name: "web", Command: "sleep 60", Dir: "relative/path"},
		"unknown signal":           {Name: "web", Command: "sleep 60", StopSignal: "BANANA"},
		"bad env key":              {Name: "web", Command: "sleep 60", Env: map[string]string{"not-a-key": "v"}},
	}
	for label, svc := range cases {
		if _, err := s.Create(svc); err == nil {
			t.Errorf("%s: Create accepted an invalid definition", label)
		}
	}
	if len(*saved) != 0 {
		t.Errorf("an invalid definition was persisted: %v", names(*saved))
	}
	if len(s.List()) != 0 {
		t.Error("an invalid definition reached the running set")
	}
}

// TestCreateAcceptsANonASCIIName: panel.yaml.example ships a Chinese service
// name, so the web UI must be able to create and edit one too. The name is
// percent-encoded into the URL by the client and decoded by ServeMux.
func TestCreateAcceptsANonASCIIName(t *testing.T) {
	s, _ := newManaged(t)

	if _, err := s.Create(config.Service{Name: "备份脚本", Command: "bash backup.sh"}); err != nil {
		t.Fatalf("Create with a Chinese name: %v", err)
	}
	if _, ok := s.Get("备份脚本"); !ok {
		t.Error("the service is not resolvable by its name")
	}
}

// TestMutationRequiresPersistence covers the deployment where there is nowhere
// to write the list. Accepting the edit in memory would look like it worked and
// then lose it on the next restart.
func TestMutationRequiresPersistence(t *testing.T) {
	s := New([]config.Service{{Name: "web", Command: "sleep 60"}})

	if _, err := s.Create(config.Service{Name: "new", Command: "sleep 60"}); !errors.Is(err, ErrNoPersist) {
		t.Errorf("Create: got %v, want ErrNoPersist", err)
	}
	if _, err := s.Update("web", config.Service{Name: "web", Command: "changed"}); !errors.Is(err, ErrNoPersist) {
		t.Errorf("Update: got %v, want ErrNoPersist", err)
	}
	if err := s.Delete("web"); !errors.Is(err, ErrNoPersist) {
		t.Errorf("Delete: got %v, want ErrNoPersist", err)
	}
}

// TestPersistFailureChangesNothing is the reason persistence runs before the
// in-memory mutation: a full disk must not leave the panel running a service its
// config file has never heard of.
func TestPersistFailureChangesNothing(t *testing.T) {
	s := New([]config.Service{{Name: "web", Command: "sleep 60"}})
	s.SetPersist(func([]config.Service) error { return errors.New("disk full") })

	if _, err := s.Create(config.Service{Name: "new", Command: "sleep 60"}); err == nil {
		t.Fatal("Create reported success although persistence failed")
	}
	if got := s.List(); len(got) != 1 || got[0].Name != "web" {
		t.Errorf("running set is %v, want just web", got)
	}
	if err := s.Delete("web"); err == nil {
		t.Fatal("Delete reported success although persistence failed")
	}
	if len(s.List()) != 1 {
		t.Error("the service was removed even though the change could not be saved")
	}
}

func TestUpdateRenamesAndKeepsOrder(t *testing.T) {
	s, saved := newManaged(t,
		config.Service{Name: "first", Command: "sleep 1"},
		config.Service{Name: "second", Command: "sleep 2"},
		config.Service{Name: "third", Command: "sleep 3"},
	)

	status, err := s.Update("second", config.Service{
		Name: "renamed", Command: "sleep 9", AutoRestart: true,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if status.Name != "renamed" || status.Command != "sleep 9" || !status.AutoRestart {
		t.Errorf("updated status = %+v, want the new name, command and autorestart", status)
	}

	want := []string{"first", "renamed", "third"}
	for i, got := range s.List() {
		if got.Name != want[i] {
			t.Errorf("List()[%d] = %q, want %q — configuration order must survive a rename",
				i, got.Name, want[i])
		}
	}
	for i, got := range names(*saved) {
		if got != want[i] {
			t.Errorf("persisted[%d] = %q, want %q", i, got, want[i])
		}
	}
	if _, ok := s.Get("second"); ok {
		t.Error("the old name is still resolvable after a rename")
	}
	if _, ok := s.Get("renamed"); !ok {
		t.Error("the new name is not resolvable after a rename")
	}
}

func TestUpdateRejectsRenameOntoAnExistingName(t *testing.T) {
	s, _ := newManaged(t,
		config.Service{Name: "a", Command: "sleep 1"},
		config.Service{Name: "b", Command: "sleep 2"},
	)

	if _, err := s.Update("a", config.Service{Name: "b", Command: "sleep 1"}); !errors.Is(err, ErrExists) {
		t.Errorf("got %v, want ErrExists", err)
	}
}

func TestUpdateAndDeleteRefuseALiveService(t *testing.T) {
	// The state is set directly rather than by starting a real process: this
	// assertion is about the guard, and spawning /bin/sh would not work on every
	// machine the tests run on.
	for _, state := range []State{StateRunning, StateBackoff} {
		s, saved := newManaged(t, config.Service{Name: "web", Command: "sleep 60"})
		proc, _ := s.Get("web")
		proc.mu.Lock()
		proc.state = state
		proc.mu.Unlock()

		if _, err := s.Update("web", config.Service{Name: "web", Command: "changed"}); !errors.Is(err, ErrRunning) {
			t.Errorf("Update on a %s service: got %v, want ErrRunning", state, err)
		}
		if err := s.Delete("web"); !errors.Is(err, ErrRunning) {
			t.Errorf("Delete on a %s service: got %v, want ErrRunning", state, err)
		}
		if len(*saved) != 0 {
			t.Errorf("a refused mutation still wrote the config file: %v", names(*saved))
		}
	}
}

func TestDeleteRemovesAndPersists(t *testing.T) {
	s, saved := newManaged(t,
		config.Service{Name: "keep", Command: "sleep 1"},
		config.Service{Name: "drop", Command: "sleep 2"},
	)

	if err := s.Delete("drop"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if got := names(*saved); len(got) != 1 || got[0] != "keep" {
		t.Errorf("persisted %v, want [keep]", got)
	}
	if _, ok := s.Get("drop"); ok {
		t.Error("the deleted service is still resolvable")
	}
	if err := s.Delete("drop"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting it again: got %v, want ErrNotFound", err)
	}
}

func TestUpdateUnknownServiceIsNotFound(t *testing.T) {
	s, _ := newManaged(t)
	if _, err := s.Update("ghost", config.Service{Name: "ghost", Command: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v, want ErrNotFound", err)
	}
}
