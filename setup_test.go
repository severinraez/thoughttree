package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/runners"
)

func TestSetUp(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		noTerminal   bool
		ok           bool
		want         string // in the output
	}{
		{name: "yes", answer: "y\n", ok: true, want: "Saved in"},
		{name: "yes in full", answer: " Yes \n", ok: true, want: "Saved in"},
		{name: "no", answer: "n\n", want: "dontAsk"},
		{name: "enter", answer: "\n", want: "dontAsk"},
		{name: "end of input", answer: "", want: "dontAsk"},
		{name: "something else", answer: "yolo\n", want: "dontAsk"},
		{name: "no terminal", answer: "y\n", noTerminal: true, want: "once in a terminal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "thoughttree", "runners.json")
			var out strings.Builder
			err := setUp(setup{path: path, workDir: "/work/shop", terminal: !tc.noTerminal}, strings.NewReader(tc.answer), &out)
			if !strings.Contains(out.String(), tc.want) || strings.Contains(out.String(), "%!") {
				t.Errorf("output lacks %q or is malformed:\n%s", tc.want, out.String())
			}
			if asked := strings.Contains(out.String(), "/work/shop"); asked == tc.noTerminal {
				t.Errorf("asked = %v", asked)
			}
			if !tc.ok {
				if !errors.Is(err, errNotSetUp) {
					t.Errorf("err = %v, want errNotSetUp", err)
				}
				if _, err := os.Stat(filepath.Dir(path)); err == nil {
					t.Error("something was written")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := runners.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			h, _ := cfg.Get(runners.HostName)
			if len(cfg.Runners()) != 1 || h.ApproveTools || !slices.Equal(h.Claude, []string{"claude", "--permission-mode", "auto"}) {
				t.Errorf("host = %+v, want only host, in auto mode and without approved tools", h)
			}
			// The next start doesn't ask.
			out.Reset()
			if err := setUp(setup{path: path, terminal: true}, strings.NewReader(""), &out); err != nil || out.Len() > 0 {
				t.Errorf("second start: err %v, output %q", err, out.String())
			}
		})
	}
}

// Any existing file is left alone, also a broken one: loadRunners reports it.
func TestSetUpKeepsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runners.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := setUp(setup{path: path, terminal: true}, strings.NewReader("y\n"), &out); err != nil || out.Len() > 0 {
		t.Errorf("err %v, output %q", err, out.String())
	}
	if err := writeNew(path, autoRunners); !errors.Is(err, os.ErrExist) {
		t.Errorf("writeNew: err = %v, want ErrExist", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{" {
		t.Errorf("file is now %q", b)
	}
}

// The example shown after a no is a valid runners file.
func TestSetupByHandExample(t *testing.T) {
	start, end := strings.Index(setupByHand, "  {\n"), strings.Index(setupByHand, "\n  }\n")
	if _, err := runners.Parse([]byte(setupByHand[start:end+4]), "/home/u"); err != nil {
		t.Error(err)
	}
}

func TestTilde(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	for in, want := range map[string]string{
		"/home/u/.config/x": "~/.config/x",
		"/home/u2/x":        "/home/u2/x",
		"/etc/x":            "/etc/x",
	} {
		if got := tilde(in); got != want {
			t.Errorf("tilde(%q) = %q, want %q", in, got, want)
		}
	}
}
