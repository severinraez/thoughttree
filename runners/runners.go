// Package runners reads the runner configuration, runners.json: the places
// where subagents can run. Runners of type "host" run claude on this machine,
// each with its own command, for example in a sandbox or in auto mode; the
// built-in one is called "host" too. Runners of type "ssh" run it elsewhere,
// through a runner process that the app reaches with a connect command such
// as ssh.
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
	"path"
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
	// TypeHost runs claude on this machine.
	TypeHost Type = "host"
	// TypeSSH runs claude through a runner process reached by a connect
	// command, such as ssh into a VM.
	TypeSSH Type = "ssh"
)

// Host defaults, used when runners.json doesn't describe "host" itself. The
// app's launcher puts it into a sandbox; what a claude command of its own does
// is not known.
const (
	hostDescription        = "the user's machine, in its sandbox"
	hostCommandDescription = "the user's machine"
)

// WorkdirArg is the placeholder in a host runner's claude command that stands
// for the subagents' working directory.
const WorkdirArg = "{workdir}"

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
	// app's arguments. For an ssh runner it runs there, so it is used as
	// written. For a host runner, ~ is expanded, and HostCommand fills in
	// the working directory. It is nil only for the runner "host" if
	// runners.json gives it no command: then the app's launcher applies.
	Claude []string
	// Workdir is the directory agents work in on an ssh runner, an absolute
	// path there. Empty means the same path as the app's working directory.
	// Always empty for host runners.
	Workdir string
	// FileLinkTransform makes the URL that opens a file on an ssh runner.
	// Empty means that the user can't choose to open links there, and always
	// for host runners, whose files Config.FileLinkTransform opens.
	FileLinkTransform FileLinkTransform
	// ApproveTools says that the built-in tools an agent is given run
	// without a permission check. In a sandbox without auto mode they need
	// that, since nobody can answer claude's questions. In auto mode it
	// would let Write and Edit skip the check. True for ssh runners.
	ApproveTools bool
	// MaxHelpers is how many helpers (claude's own subagents, started with
	// its Agent tool) an agent may have running at once, and MaxHelperDepth
	// how deep they may nest: with 1, helpers can't start helpers. If either
	// is 0, agents don't get the Agent tool (see Helpers).
	MaxHelpers     int
	MaxHelperDepth int
	// Skills says whether agents get the Skill tool.
	Skills bool
	// Start, Stop and Connect are host commands, with ~ expanded. Start and
	// Connect are set for every ssh runner, Stop may be empty.
	Start   []string
	Stop    []string
	Connect []string
}

// What an agent may do with helpers and skills if runners.json doesn't say.
const (
	DefaultMaxHelpers     = 4
	DefaultMaxHelperDepth = 1
	DefaultSkills         = true
)

// Helpers reports whether agents on the runner can start helpers.
func (r *Runner) Helpers() bool { return r.MaxHelpers > 0 && r.MaxHelperDepth > 0 }

// HostCommand returns the command that starts claude for a host runner, with
// workDir in the place of WorkdirArg, or nil if the runner has none.
func (r *Runner) HostCommand(workDir string) []string {
	if r.Claude == nil {
		return nil
	}
	cmd := make([]string, len(r.Claude))
	for i, a := range r.Claude {
		cmd[i] = strings.ReplaceAll(a, WorkdirArg, workDir)
	}
	return cmd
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
	// FileLinkTransform makes the URL that opens a file on this machine.
	FileLinkTransform FileLinkTransform
	VMShares          VMShares // what Warnings checks the commands against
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
	FileLinkTransform FileLinkTransform `json:"fileLinkTransform"`

	Runners json.RawMessage `json:"runners"`
	NewIdea *struct {
		Allowed []string `json:"allowed"`
		Default string   `json:"default"`
	} `json:"new_idea"`
	VMShares fileVMShares `json:"vm_shares"`
}

type fileVMShares struct {
	Dirs  []string `json:"dirs"`
	Allow []string `json:"allow"`
}

type fileRunner struct {
	Type        Type     `json:"type"`
	Description string   `json:"description"`
	UseFor      string   `json:"use_for"`
	Color       string   `json:"color"`
	Claude      []string `json:"claude"`
	Workdir     *string  `json:"workdir"`
	Approve     *bool    `json:"approve_tools"`
	MaxHelpers  *int     `json:"max_helpers"`
	MaxDepth    *int     `json:"max_helper_depth"`
	Skills      *bool    `json:"skills"`
	Start       []string `json:"start"`
	Stop        []string `json:"stop"`
	Connect     []string `json:"connect"`

	FileLinkTransform FileLinkTransform `json:"fileLinkTransform"`
}

// setHelpers sets r's limits for helpers and skills from fr.
func setHelpers(r *Runner, fr fileRunner) error {
	r.MaxHelpers, r.MaxHelperDepth, r.Skills = DefaultMaxHelpers, DefaultMaxHelperDepth, DefaultSkills
	for _, f := range []struct {
		name string
		from *int
		to   *int
	}{{"max_helpers", fr.MaxHelpers, &r.MaxHelpers}, {"max_helper_depth", fr.MaxDepth, &r.MaxHelperDepth}} {
		if f.from == nil {
			continue
		}
		if *f.from < 0 {
			return fmt.Errorf("runner %q: %s is %d; it must be 0 (no helpers) or more", r.Name, f.name, *f.from)
		}
		*f.to = *f.from
	}
	if fr.Skills != nil {
		r.Skills = *fr.Skills
	}
	return nil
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

	c := &Config{FileLinkTransform: DefaultFileLinkTransform}
	if f.FileLinkTransform != "" {
		if err := f.FileLinkTransform.check(); err != nil {
			return nil, err
		}
		c.FileLinkTransform = f.FileLinkTransform
	}
	if c.VMShares, err = newVMShares(f.VMShares, home); err != nil {
		return nil, err
	}
	host := &Runner{Name: HostName, Type: TypeHost, Description: hostDescription, ApproveTools: true}
	if err := setHelpers(host, fileRunner{}); err != nil {
		return nil, err
	}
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
			if fr.Type != TypeHost {
				return nil, fmt.Errorf("runner %q: type must be %q", HostName, TypeHost)
			}
			if fr.Color != "" && fr.Color != hostHue {
				return nil, fmt.Errorf("runner %q: its color is always %s", HostName, hostHue)
			}
			if fr.Claude != nil {
				r, err := newHost(name, fr, home)
				if err != nil {
					return nil, err
				}
				*host = *r
				if host.Description == "" {
					host.Description = hostCommandDescription
				}
				continue
			}
			if err := checkHostFields(name, fr); err != nil {
				return nil, err
			}
			if fr.Approve != nil {
				return nil, fmt.Errorf("runner %q: approve_tools needs claude: without it, the app's launcher starts claude with the tools approved", name)
			}
			if fr.Description != "" {
				host.Description = fr.Description
			}
			host.UseFor = fr.UseFor
			if err := setHelpers(host, fr); err != nil {
				return nil, err
			}
			continue
		}
		if !validName.MatchString(name) {
			return nil, fmt.Errorf("runner %q: a name has lowercase letters, digits, - and _, and starts with a letter or digit", name)
		}
		r, err := newRunner(name, fr, home)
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

// newRunner returns the runner that fr describes, of either type.
func newRunner(name string, fr fileRunner, home string) (*Runner, error) {
	switch fr.Type {
	case TypeSSH:
		return newSSH(name, fr, home)
	case TypeHost:
		return newHost(name, fr, home)
	case "":
		return nil, fmt.Errorf("runner %q: type is missing (%q or %q)", name, TypeHost, TypeSSH)
	}
	return nil, fmt.Errorf("runner %q: unknown type %q (%q or %q)", name, fr.Type, TypeHost, TypeSSH)
}

// checkHostFields refuses the fields that only ssh runners have.
func checkHostFields(name string, fr fileRunner) error {
	if fr.Start != nil || fr.Stop != nil || fr.Connect != nil {
		return fmt.Errorf("runner %q: start, stop and connect are only for type %q", name, TypeSSH)
	}
	if fr.Workdir != nil {
		return fmt.Errorf("runner %q: workdir is only for type %q; agents on this machine work in the app's -workdir", name, TypeSSH)
	}
	if fr.FileLinkTransform != "" {
		return fmt.Errorf("runner %q: fileLinkTransform is only for type %q; the one next to \"runners\" is for files on this machine", name, TypeSSH)
	}
	return nil
}

// newHost returns a host runner with a claude command of its own. Without
// approve_tools, tools are not approved: a runner whose command forgets the
// sandbox then refuses tools rather than running them unchecked.
func newHost(name string, fr fileRunner, home string) (*Runner, error) {
	if err := checkHostFields(name, fr); err != nil {
		return nil, err
	}
	if fr.Claude == nil {
		return nil, fmt.Errorf("runner %q: type %q needs claude, the command that starts claude; only the runner %q goes without", name, TypeHost, HostName)
	}
	if len(fr.Claude) == 0 || fr.Claude[0] == "" {
		return nil, fmt.Errorf("runner %q: claude has an empty command", name)
	}
	claude := expandAll(fr.Claude, home)
	// A relative path would be looked up in the agents' working directory,
	// which they can write.
	if strings.Contains(claude[0], "/") && !filepath.IsAbs(claude[0]) {
		return nil, fmt.Errorf("runner %q: claude starts with the relative path %q; use an absolute one, or ~/", name, claude[0])
	}
	r := &Runner{
		Name:         name,
		Type:         TypeHost,
		Description:  fr.Description,
		UseFor:       fr.UseFor,
		Claude:       claude,
		ApproveTools: fr.Approve != nil && *fr.Approve,
	}
	if err := setHelpers(r, fr); err != nil {
		return nil, err
	}
	return r, nil
}

func newSSH(name string, fr fileRunner, home string) (*Runner, error) {
	if fr.Approve != nil {
		return nil, fmt.Errorf("runner %q: approve_tools is only for type %q", name, TypeHost)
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
	workdir := ""
	if fr.Workdir != nil {
		// ~ would have to be the home there, which the app doesn't know.
		if !path.IsAbs(*fr.Workdir) {
			return nil, fmt.Errorf("runner %q: workdir %q is not an absolute path on the runner", name, *fr.Workdir)
		}
		workdir = path.Clean(*fr.Workdir)
	}
	if fr.FileLinkTransform != "" {
		if err := fr.FileLinkTransform.check(); err != nil {
			return nil, fmt.Errorf("runner %q: %w", name, err)
		}
	}
	r := &Runner{
		Name:        name,
		Type:        TypeSSH,
		Workdir:     workdir,
		Description: fr.Description,
		UseFor:      fr.UseFor,
		Claude:      slices.Clone(claude),
		Start:       expandAll(fr.Start, home),
		Stop:        expandAll(fr.Stop, home),
		Connect:     expandAll(fr.Connect, home),

		ApproveTools: true,

		FileLinkTransform: fr.FileLinkTransform,
	}
	if err := setHelpers(r, fr); err != nil {
		return nil, err
	}
	return r, nil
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
