package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/severinraez/thoughttree/runners"
)

// errNotSetUp says that there is no runners file and the user didn't agree to
// one. They have been told what to do, so it needs no message of its own.
var errNotSetUp = errors.New("thoughttree is not set up")

// autoRunners is the runners file that setUp writes: only host, with claude
// in auto mode.
const autoRunners = `{
  "runners": {
    "host": {
      "type": "host",
      "description": "the user's machine without a sandbox; claude's auto mode checks risky actions",
      "claude": ["claude", "--permission-mode", "auto"],
      "approve_tools": false
    }
  }
}
`

// The texts of setUp. %[1]s is the runners file, in setupQuestion %[2]s says
// which directory the agents work in and %[3]s is its path.
const (
	setupQuestion = `
thoughttree isn't set up yet. How should its agents run?

  y  Claude Code on this machine, as you, in auto mode and without a
     sandbox. Saved in %[1]s; delete that
     file to be asked again.
  N  Configure it yourself in that file, for example Claude with fewer
     permissions, in a sandbox or in a VM. Changes nothing now, shows you
     how and quits.

What you agree to with y, for every folder you start thoughttree in:

  - Agents can read every file you can read, including keys and passwords.
  - They change files in the folder %[2]s (now
    %[3]s) without asking.
  - They run commands and use the web and your logins, such as git and gh.
    They can push to that folder's repository.
  - A model checks risky actions and blocks some of them. It can be wrong.
    Nobody asks you before each action.

Set up auto mode without a sandbox? [y/N] `

	setupByHand = `
Nothing was set up. To choose yourself how agents run, create
%[1]s, for example:

  {
    "runners": {
      "host": {
        "type": "host",
        "claude": ["claude", "--permission-mode", "dontAsk"]
      }
    }
  }

"claude" is the command that starts Claude Code:

  - Fewer permissions: as above. Agents can then do only what your Claude
    settings allow; everything else that needs permission is refused.
  - Sandbox: put your sandbox's command in front of claude. If the sandbox
    is what protects you, add "approve_tools": true, or agents are refused
    most actions.
  - VM or another machine: add a runner of type "ssh".

All options and examples: docs/runners.md in the thoughttree repository.
Then start thoughttree again. It won't ask once the file exists.
`

	setupNoTerminal = `
Or start thoughttree once in a terminal: it then offers to set up Claude's
auto mode for you.
`
)

// setup is what setUp needs to know.
type setup struct {
	path       string // the runners file
	workDir    string // where subagents work, absolute
	workDirSet bool   // whether that was given with -workdir
	terminal   bool   // whether someone can answer on in
}

// setUp makes sure that there is a runners file: if s.path is missing, it asks
// on out whether agents may run in claude's auto mode, and writes the file if
// the answer on in is yes. Otherwise it explains how to write the file and
// returns errNotSetUp. It never changes a file that exists. One that can't be
// looked at, as in a sandbox, is left to loadRunners.
func setUp(s setup, in io.Reader, out io.Writer) error {
	if _, err := os.Stat(s.path); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	shown := tilde(s.path)
	if !s.terminal {
		fmt.Fprintf(out, setupByHand+setupNoTerminal, shown)
		return errNotSetUp
	}
	folder := "you start thoughttree in"
	if s.workDirSet {
		folder = "given with -workdir"
	}
	fmt.Fprintf(out, setupQuestion, shown, folder, s.workDir)
	// An error, such as the end of the input, leaves the answer empty: a no.
	answer, _ := bufio.NewReader(in).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
	default:
		fmt.Fprintf(out, setupByHand, shown)
		return errNotSetUp
	}
	if err := writeNew(s.path, autoRunners); err != nil {
		return fmt.Errorf("saving the setup: %w", err)
	}
	fmt.Fprintf(out, "\nSaved in %s.\n\n", shown)
	return nil
}

// writeNew writes a file that must not exist yet, and its directory.
func writeNew(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(content)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(path) // half a file would keep the app from starting
	}
	return err
}

// runnersPath returns the runners file to use: the one given with -runners,
// or the default.
func runnersPath(given string) (string, error) {
	if given != "" {
		return filepath.Abs(given)
	}
	return runners.DefaultPath()
}

// onTerminal reports whether the user can see a question on stderr and answer
// it on stdin. /dev/null counts as a terminal here; reading from it gives no
// answer, which setUp takes as a no.
func onTerminal() bool {
	for _, f := range []*os.File{os.Stdin, os.Stderr} {
		if fi, err := f.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
			return false
		}
	}
	return true
}

// tilde shortens the home directory at the start of path to ~.
func tilde(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || path == home || !within(path, home) {
		return path
	}
	rel, err := filepath.Rel(home, path)
	if err != nil {
		return path
	}
	return filepath.Join("~", rel)
}
