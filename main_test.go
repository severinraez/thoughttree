package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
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
