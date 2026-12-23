package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/remote"
	"github.com/severinraez/thoughttree/runners"
)

// In the sandbox of nthoughttree the default runners file can't be read, and
// the app runs with only host. A file named with -runners must be readable.
func TestLoadRunnersUnreadable(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	path := filepath.Join(config, "thoughttree", "runners.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"runners": {"vm": {"type": "ssh", "start": ["/bin/true"], "connect": ["ssh", "vm"]}}}`), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("this user can read files without permission")
	}

	cfg, executors, err := loadRunners("", "localhost:8080", nil)
	if err != nil {
		t.Fatalf("default file: %v", err)
	}
	if rs := cfg.Runners(); len(rs) != 1 || rs[0].Name != "host" || len(executors) != 0 {
		t.Errorf("default file: %d runners, %d executors, want only host", len(rs), len(executors))
	}
	if _, _, err := loadRunners(path, "localhost:8080", nil); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("-runners: err = %v, want a permission error", err)
	}

	// Once it can be read, its runners are there; a broken file is an error.
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, executors, err = loadRunners("", "localhost:8080", nil); err != nil || len(executors) != 1 {
		t.Errorf("readable: %d executors, err %v", len(executors), err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadRunners("", "localhost:8080", nil); err == nil {
		t.Error("a broken default file is not an error")
	}
}

// The claude command of a host runner must exist, and one for host replaces
// the launcher, which then need not exist.
func TestHostRunnerCommands(t *testing.T) {
	dir := t.TempDir()
	path, nagent := filepath.Join(dir, "runners.json"), filepath.Join(dir, "nagent")
	write := func(p, s string, mode fs.FileMode) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(path, `{"runners": {"host": {"type": "host", "claude": ["`+nagent+`", "{workdir}"], "approve_tools": true}}}`, 0o600)
	if _, _, err := loadRunners(path, "localhost:8080", nil); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing command: err = %v", err)
	}
	write(nagent, "#!/bin/sh\n", 0o755)
	cfg, executors, err := loadRunners(path, "localhost:8080", nil)
	if err != nil || len(executors) != 0 {
		t.Fatalf("%d executors, err %v", len(executors), err)
	}
	if cmd, err := launcherCommand(cfg, "/nope", "/work"); cmd != nil || err != nil {
		t.Errorf("host has a command: launcher %q, %v", cmd, err)
	}

	if _, err := launcherCommand(runners.Default(), "/nope", "/work"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing launcher: err = %v", err)
	}
	if cmd, err := launcherCommand(runners.Default(), nagent, "/work"); err != nil || !slices.Equal(cmd, []string{nagent, "/work"}) {
		t.Errorf("launcher = %q, %v", cmd, err)
	}
}

// Several runners are closed at the same time, not one after the other.
func TestCloseRunnersTogether(t *testing.T) {
	executors := map[string]app.RunnerExecutor{}
	for _, name := range []string{"a", "b", "c"} {
		e := remote.NewExecutor(remote.Options{
			Name:    name,
			Start:   []string{"sh", "-c", "echo started"},
			Connect: []string{"false"},
			Stop:    []string{"sleep", "1"},
		})
		// Connecting fails, but the start said "started", so Close runs stop.
		if _, err := e.Connect(context.Background()); err == nil {
			t.Fatal("connected")
		}
		executors[name] = runnerExecutor{e}
	}
	begin := time.Now()
	closeRunners(executors)
	if d := time.Since(begin); d < time.Second || d > 2500*time.Millisecond {
		t.Errorf("closing took %v, want about 1s", d)
	}
}
