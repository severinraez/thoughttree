// Package runners reads the runner configuration, runners.json: the places
// where subagents can run. The built-in runner "host" runs claude on this
// machine as before; runners of type "ssh" run it elsewhere, through a
// runner process that the app reaches with a connect command such as ssh.
//
// The file lives outside every repository, share and ideas directory, by
// default ~/.config/thoughttree/runners.json, because the app runs the
// commands it names. A missing file means that only "host" exists.
package runners

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// HostName is the name of the built-in runner on this machine. It always
// exists, whether runners.json lists it or not, and the control agent always
// runs on it.
const HostName = "host"

// Type says how a runner comes up and how the app talks to it.
type Type string

const (
	// TypeHost runs claude on this machine, as the app always has.
	TypeHost Type = "host"
	// TypeSSH runs claude through a runner process reached by a connect
	// command, such as ssh into a VM.
	TypeSSH Type = "ssh"
)

// Host defaults, used when runners.json doesn't describe "host" itself.
const (
	hostDescription = "the user's machine, in its sandbox"
)

// Runner is one configured runner.
type Runner struct {
	// Name is the runner's key in runners.json, such as "devvm".
	Name string
	Type Type
	// Description and UseFor are what the control agent is told about the
	// runner.
	Description string
	UseFor      string
	// Color is the runner's colour in the agent bar.
	Color Color
	// Claude is the command that starts claude on the runner, before the
	// app's arguments. Only for ssh runners; it runs there, so it is used
	// as written (no ~ expansion).
	Claude []string
	// Start, Stop and Connect are host commands, with ~ expanded. Start and
	// Connect are set for every ssh runner, Stop may be empty.
	Start   []string
	Stop    []string
	Connect []string
}

// NewIdea is what a new idea starts with: the runners it allows and the
// default among them.
type NewIdea struct {
	Allowed []string
	Default string
}

// Config is the parsed runners.json.
type Config struct {
	runners []*Runner // host first, then file order
	NewIdea NewIdea
}

// DefaultPath returns ~/.config/thoughttree/runners.json, or the same under
// $XDG_CONFIG_HOME if that is set.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("runners: %w", err)
	}
	return filepath.Join(dir, "thoughttree", "runners.json"), nil
}

// Default returns the configuration without a runners.json: only "host",
// which new ideas allow and default to.
func Default() *Config {
	c, err := parse(nil, "")
	if err != nil {
		panic(err) // the empty config is always valid
	}
	return c
}

// Load reads and validates the file at path. A missing file gives Default.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("runners: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("runners: %w", err)
	}
	c, err := Parse(data, home)
	if err != nil {
		return nil, fmt.Errorf("runners: %s: %w", path, err)
	}
	return c, nil
}

// Parse validates the content of a runners.json. home is the directory that
// a leading ~ in the host commands stands for.
func Parse(data []byte, home string) (*Config, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("empty file")
	}
	return parse(data, home)
}

// file and fileRunner mirror the JSON. Runners are read separately, to keep
// their order.
type file struct {
	Runners json.RawMessage `json:"runners"`
	NewIdea *struct {
		Allowed []string `json:"allowed"`
		Default string   `json:"default"`
	} `json:"new_idea"`
}

type fileRunner struct {
	Type        Type     `json:"type"`
	Description string   `json:"description"`
	UseFor      string   `json:"use_for"`
	Color       string   `json:"color"`
	Claude      []string `json:"claude"`
	Start       []string `json:"start"`
	Stop        []string `json:"stop"`
	Connect     []string `json:"connect"`
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

func parse(data []byte, home string) (*Config, error) {
	var f file
	if data != nil {
		if err := strictUnmarshal(data, &f); err != nil {
			return nil, err
		}
	}
	names, raws, err := orderedObject(f.Runners)
	if err != nil {
		return nil, fmt.Errorf("runners: %w", err)
	}

	c := &Config{}
	host := &Runner{Name: HostName, Type: TypeHost, Description: hostDescription}
	c.runners = append(c.runners, host)
	var explicit []Color // colours set with "color", which the palette skips
	type pending struct {
		r   *Runner
		hue string
	}
	var others []pending
	for i, name := range names {
		var fr fileRunner
		if err := strictUnmarshal(raws[i], &fr); err != nil {
			return nil, fmt.Errorf("runner %q: %w", name, err)
		}
		if name == HostName {
			if err := checkHost(fr); err != nil {
				return nil, err
			}
			if fr.Description != "" {
				host.Description = fr.Description
			}
			host.UseFor = fr.UseFor
			continue
		}
		if !validName.MatchString(name) {
			return nil, fmt.Errorf("runner %q: a name has lowercase letters, digits, - and _, and starts with a letter or digit", name)
		}
		r, err := newSSH(name, fr, home)
		if err != nil {
			return nil, err
		}
		if fr.Color != "" {
			col, ok := hueColor(fr.Color)
			if !ok {
				return nil, fmt.Errorf("runner %q: unknown color %q (one of %s)", name, fr.Color, strings.Join(hueNames(), ", "))
			}
			explicit = append(explicit, col)
		}
		others = append(others, pending{r, fr.Color})
	}
	assign := newPalette(explicit)
	host.Color = mustHue(hostHue)
	for _, p := range others {
		if p.hue != "" {
			p.r.Color = mustHue(p.hue)
		} else {
			p.r.Color = assign.next()
		}
		c.runners = append(c.runners, p.r)
	}

	c.NewIdea = NewIdea{Allowed: []string{HostName}, Default: HostName}
	if f.NewIdea != nil {
		ni := NewIdea{Allowed: f.NewIdea.Allowed, Default: f.NewIdea.Default}
		if err := c.checkNewIdea(ni); err != nil {
			return nil, err
		}
		c.NewIdea = ni
	}
	return c, nil
}

func checkHost(fr fileRunner) error {
	if fr.Type != TypeHost {
		return fmt.Errorf("runner %q: type must be %q", HostName, TypeHost)
	}
	if fr.Color != "" && fr.Color != hostHue {
		return fmt.Errorf("runner %q: its color is always %s", HostName, hostHue)
	}
	if fr.Claude != nil || fr.Start != nil || fr.Stop != nil || fr.Connect != nil {
		return fmt.Errorf("runner %q: claude, start, stop and connect are only for type %q", HostName, TypeSSH)
	}
	return nil
}

func newSSH(name string, fr fileRunner, home string) (*Runner, error) {
	switch fr.Type {
	case TypeSSH:
	case TypeHost:
		return nil, fmt.Errorf("runner %q: only the runner %q has type %q", name, HostName, TypeHost)
	case "":
		return nil, fmt.Errorf("runner %q: type is missing (%q)", name, TypeSSH)
	default:
		return nil, fmt.Errorf("runner %q: unknown type %q (%q or %q)", name, fr.Type, TypeHost, TypeSSH)
	}
	if len(fr.Start) == 0 || fr.Start[0] == "" {
		return nil, fmt.Errorf("runner %q: type %q needs start", name, TypeSSH)
	}
	if len(fr.Connect) == 0 || fr.Connect[0] == "" {
		return nil, fmt.Errorf("runner %q: type %q needs connect", name, TypeSSH)
	}
	if len(fr.Stop) > 0 && fr.Stop[0] == "" {
		return nil, fmt.Errorf("runner %q: stop has an empty command", name)
	}
	claude := fr.Claude
	if claude == nil {
		claude = []string{"claude"}
	}
	if len(claude) == 0 || claude[0] == "" {
		return nil, fmt.Errorf("runner %q: claude has an empty command", name)
	}
	return &Runner{
		Name:        name,
		Type:        TypeSSH,
		Description: fr.Description,
		UseFor:      fr.UseFor,
		Claude:      slices.Clone(claude),
		Start:       expandAll(fr.Start, home),
		Stop:        expandAll(fr.Stop, home),
		Connect:     expandAll(fr.Connect, home),
	}, nil
}

func (c *Config) checkNewIdea(ni NewIdea) error {
	if len(ni.Allowed) == 0 {
		return errors.New("new_idea: allowed needs at least one runner")
	}
	for i, n := range ni.Allowed {
		if _, ok := c.Get(n); !ok {
			return fmt.Errorf("new_idea: allowed names %q, which is not configured", n)
		}
		if slices.Contains(ni.Allowed[:i], n) {
			return fmt.Errorf("new_idea: allowed names %q twice", n)
		}
	}
	if ni.Default == "" {
		return errors.New("new_idea: default is missing")
	}
	if !slices.Contains(ni.Allowed, ni.Default) {
		return fmt.Errorf("new_idea: default %q is not among the allowed runners", ni.Default)
	}
	return nil
}

// Runners returns all runners: host first, then the others in file order.
func (c *Config) Runners() []*Runner {
	return slices.Clone(c.runners)
}

// Get returns the runner with the given name.
func (c *Config) Get(name string) (*Runner, bool) {
	for _, r := range c.runners {
		if r.Name == name {
			return r, true
		}
	}
	return nil, false
}

// strictUnmarshal decodes one JSON value and refuses unknown fields, so that
// a misspelt key is an error rather than silently ignored.
func strictUnmarshal(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("unexpected data after the JSON value")
	}
	return nil
}

// orderedObject splits a JSON object into its keys and values in file order,
// which encoding/json's maps lose. A missing or null object gives none.
func orderedObject(raw json.RawMessage) ([]string, []json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, nil, errors.New("must be an object")
	}
	var names []string
	var values []json.RawMessage
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		name := tok.(string) // object keys are always strings
		if slices.Contains(names, name) {
			return nil, nil, fmt.Errorf("%q is listed twice", name)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		names = append(names, name)
		values = append(values, v)
	}
	return names, values, nil
}

// expandAll expands a leading ~ in each argument, and after the = of an
// option value such as UserKnownHostsFile=~/x.
func expandAll(args []string, home string) []string {
	if args == nil {
		return nil
	}
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = expand(a, home)
	}
	return out
}

func expand(arg, home string) string {
	if arg == "~" {
		return home
	}
	if strings.HasPrefix(arg, "~/") {
		return filepath.Join(home, arg[2:])
	}
	if k, v, ok := strings.Cut(arg, "="); ok && !strings.ContainsAny(k, "/ ") && (v == "~" || strings.HasPrefix(v, "~/")) {
		return k + "=" + expand(v, home)
	}
	return arg
}
