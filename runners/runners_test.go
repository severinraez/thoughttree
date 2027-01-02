package runners

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

const home = "/home/u"

// devvm is the example from the spec (e114f87f), with a second ssh runner.
const devvm = `{
  "runners": {
    "host":  { "type": "host", "description": "the user's machine, in its sandbox", "use_for": "web research, reading docs and code" },
    "devvm": {
      "type": "ssh",
      "description": "Ubuntu VM with the code under /home/me/dev/project, devcontainers, full network",
      "use_for": "editing code, builds, tests, git, test apps",
      "color": "pink",
      "claude":  ["/home/dev/.local/bin/claude", "--dangerously-skip-permissions"],
      "start":   ["~/.config/thoughttree/runners/devvm-start"],
      "stop":    ["~/dev/project/vm/bin/sandbox", "stop"],
      "connect": ["ssh", "-T", "-a", "-o", "ControlPath=none", "-o", "SendEnv=CLAUDE_CODE_OAUTH_TOKEN",
                   "-o", "UserKnownHostsFile=~/.local/share/sandbox/my-vm/known_hosts", "dev@192.0.2.10"]
    },
    "otherproj-vm": { "type": "ssh", "start": ["/opt/start"], "connect": ["ssh", "x"] }
  },
  "new_idea": { "allowed": ["host", "devvm"], "default": "devvm" }
}`

func TestParseExample(t *testing.T) {
	c, err := Parse([]byte(devvm), home)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range c.Runners() {
		names = append(names, r.Name)
	}
	if want := []string{"host", "devvm", "otherproj-vm"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	d, ok := c.Get("devvm")
	if !ok {
		t.Fatal("no devvm")
	}
	want := &Runner{
		Name:         "devvm",
		Type:         TypeSSH,
		Description:  "Ubuntu VM with the code under /home/me/dev/project, devcontainers, full network",
		UseFor:       "editing code, builds, tests, git, test apps",
		Color:        hues["pink"],
		Claude:       []string{"/home/dev/.local/bin/claude", "--dangerously-skip-permissions"},
		Start:        []string{"/home/u/.config/thoughttree/runners/devvm-start"},
		Stop:         []string{"/home/u/dev/project/vm/bin/sandbox", "stop"},
		ApproveTools: true,
		MaxHelpers:   4, MaxHelperDepth: 1, Skills: true,
		Connect: []string{"ssh", "-T", "-a", "-o", "ControlPath=none", "-o", "SendEnv=CLAUDE_CODE_OAUTH_TOKEN",
			"-o", "UserKnownHostsFile=/home/u/.local/share/sandbox/my-vm/known_hosts", "dev@192.0.2.10"},
	}
	if !reflect.DeepEqual(d, want) {
		t.Errorf("devvm =\n%+v\nwant\n%+v", d, want)
	}
	o, _ := c.Get("otherproj-vm")
	if !reflect.DeepEqual(o.Claude, []string{"claude"}) || o.Stop != nil {
		t.Errorf("otherproj-vm claude %v stop %v, want [claude] and none", o.Claude, o.Stop)
	}
	h, _ := c.Get("host")
	if h.Type != TypeHost || h.UseFor != "web research, reading docs and code" || h.Color.Hue != "sky" {
		t.Errorf("host = %+v", h)
	}
	if want := (NewIdea{Allowed: []string{"host", "devvm"}, Default: "devvm"}); !reflect.DeepEqual(c.NewIdea, want) {
		t.Errorf("new idea = %+v, want %+v", c.NewIdea, want)
	}
	if _, ok := c.Get("nope"); ok {
		t.Error("Get found a runner that isn't configured")
	}
}

func TestDefaults(t *testing.T) {
	check := func(t *testing.T, c *Config) {
		t.Helper()
		rs := c.Runners()
		if len(rs) != 1 || rs[0].Name != "host" || rs[0].Type != TypeHost || rs[0].Color.Hue != "sky" || rs[0].Description == "" {
			t.Errorf("runners = %+v, want only host", rs)
		}
		if want := (NewIdea{Allowed: []string{"host"}, Default: "host"}); !reflect.DeepEqual(c.NewIdea, want) {
			t.Errorf("new idea = %+v, want %+v", c.NewIdea, want)
		}
	}
	t.Run("Default", func(t *testing.T) { check(t, Default()) })
	t.Run("missing file", func(t *testing.T) {
		c, err := Load(filepath.Join(t.TempDir(), "runners.json"))
		if err != nil {
			t.Fatal(err)
		}
		check(t, c)
	})
	for _, in := range []string{`{}`, `{"runners": {}}`, `{"runners": null}`, `{"runners": {"host": {"type": "host"}}}`} {
		t.Run(in, func(t *testing.T) {
			c, err := Parse([]byte(in), home)
			if err != nil {
				t.Fatal(err)
			}
			check(t, c)
		})
	}
}

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runners.json")
	if err := os.WriteFile(path, []byte(devvm), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get("devvm"); !ok {
		t.Error("no devvm")
	}
	if err := os.WriteFile(path, []byte(`{"runners": {"x": {}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("err = %v, want one naming the file", err)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	p, err := DefaultPath()
	if err != nil || p != "/cfg/thoughttree/runners.json" {
		t.Errorf("DefaultPath() = %q, %v", p, err)
	}
}

func TestParseErrors(t *testing.T) {
	ssh := `"type": "ssh", "start": ["/s"], "connect": ["ssh", "h"]`
	tests := []struct {
		name, in, want string
	}{
		{"empty", ``, "empty file"},
		{"not json", `{`, "unexpected EOF"},
		{"trailing data", `{} {}`, "after the JSON value"},
		{"unknown top field", `{"runner": {}}`, `unknown field "runner"`},
		{"runners not an object", `{"runners": []}`, "must be an object"},
		{"duplicate runner", `{"runners": {"a": {` + ssh + `}, "a": {` + ssh + `}}}`, `"a" is listed twice`},
		{"unknown runner field", `{"runners": {"a": {` + ssh + `, "colour": "pink"}}}`, `unknown field "colour"`},
		{"bad name", `{"runners": {"Dev VM": {` + ssh + `}}}`, `runner "Dev VM": a name has`},
		{"missing type", `{"runners": {"a": {"start": ["/s"], "connect": ["c"]}}}`, `runner "a": type is missing`},
		{"unknown type", `{"runners": {"a": {"type": "docker"}}}`, `unknown type "docker"`},
		{"second host without claude", `{"runners": {"a": {"type": "host"}}}`, `needs claude`},
		{"second host with connect", `{"runners": {"a": {"type": "host", "claude": ["claude"], "connect": ["ssh"]}}}`, `only for type "ssh"`},
		{"second host empty claude", `{"runners": {"a": {"type": "host", "claude": []}}}`, "claude has an empty command"},
		{"host relative claude", `{"runners": {"host": {"type": "host", "claude": ["scripts/nagent"]}}}`, "relative path"},
		{"host approve without claude", `{"runners": {"host": {"type": "host", "approve_tools": false}}}`, "approve_tools needs claude"},
		{"ssh approve", `{"runners": {"a": {` + ssh + `, "approve_tools": false}}}`, `approve_tools is only for type "host"`},
		{"ssh relative workdir", `{"runners": {"a": {` + ssh + `, "workdir": "~/project"}}}`, "not an absolute path"},
		{"ssh empty workdir", `{"runners": {"a": {` + ssh + `, "workdir": ""}}}`, "not an absolute path"},
		{"host workdir", `{"runners": {"host": {"type": "host", "workdir": "/w"}}}`, `workdir is only for type "ssh"`},
		{"second host workdir", `{"runners": {"a": {"type": "host", "claude": ["claude"], "workdir": "/w"}}}`, `workdir is only for type "ssh"`},
		{"host wrong type", `{"runners": {"host": {` + ssh + `}}}`, `runner "host": type must be "host"`},
		{"host with start", `{"runners": {"host": {"type": "host", "start": ["/s"]}}}`, `only for type "ssh"`},
		{"host colour", `{"runners": {"host": {"type": "host", "color": "pink"}}}`, "always sky"},
		{"ssh without start", `{"runners": {"a": {"type": "ssh", "connect": ["c"]}}}`, "needs start"},
		{"ssh empty start", `{"runners": {"a": {"type": "ssh", "start": [""], "connect": ["c"]}}}`, "needs start"},
		{"ssh without connect", `{"runners": {"a": {"type": "ssh", "start": ["/s"]}}}`, "needs connect"},
		{"ssh empty stop", `{"runners": {"a": {` + ssh + `, "stop": [""]}}}`, "stop has an empty command"},
		{"ssh empty claude", `{"runners": {"a": {` + ssh + `, "claude": []}}}`, "claude has an empty command"},
		{"unknown colour", `{"runners": {"a": {` + ssh + `, "color": "mauve"}}}`, `unknown color "mauve"`},
		{"new idea none allowed", `{"new_idea": {"allowed": [], "default": "host"}}`, "at least one runner"},
		{"new idea unknown", `{"new_idea": {"allowed": ["host", "vm"], "default": "host"}}`, `"vm", which is not configured`},
		{"new idea twice", `{"new_idea": {"allowed": ["host", "host"], "default": "host"}}`, `"host" twice`},
		{"new idea no default", `{"new_idea": {"allowed": ["host"]}}`, "default is missing"},
		{"new idea default not allowed", `{"runners": {"a": {` + ssh + `}}, "new_idea": {"allowed": ["host"], "default": "a"}}`, `default "a" is not among`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.in), home)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

func TestExpand(t *testing.T) {
	for in, want := range map[string]string{
		"~":                       "/home/u",
		"~/":                      "/home/u",
		"~/a/b":                   "/home/u/a/b",
		"~other/a":                "~other/a",
		"a~/b":                    "a~/b",
		"UserKnownHostsFile=~/kh": "UserKnownHostsFile=/home/u/kh",
		"-oFile=~":                "-oFile=/home/u",
		"/x=~/y":                  "/x=~/y", // not an option
		"dev@host":                "dev@host",
	} {
		if got := expand(in, home); got != want {
			t.Errorf("expand(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestColors checks the colour order: host is sky, the others take the
// palette in file order, skipping the hues set with "color".
func TestColors(t *testing.T) {
	var b strings.Builder
	cases := []struct{ name, in string }{
		{"file order", `{"runners": {"a": {S}, "b": {S}, "c": {S}, "d": {S}, "e": {S}, "f": {S}, "g": {S}, "h": {S}}}`},
		{"explicit colours are skipped", `{"runners": {"a": {S}, "b": {S, "color": "violet"}, "c": {S}, "host": {"type": "host"}, "d": {S, "color": "red"}, "e": {S}}}`},
		{"spec example", devvm},
	}
	for _, tc := range cases {
		in := strings.ReplaceAll(tc.in, "{S", `{"type": "ssh", "start": ["/s"], "connect": ["c"]`)
		c, err := Parse([]byte(in), home)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		b.WriteString("# " + tc.name + "\n")
		for _, r := range c.Runners() {
			col := r.Color
			b.WriteString(strings.Join([]string{r.Name, col.Hue, col.Active, col.Inactive, col.InactiveText, col.Text, col.Stroke}, " ") + "\n")
		}
		b.WriteString("\n")
	}
	golden(t, "colors.golden", b.String())
}

// TestPaletteOrder pins the hue order decided in 81ed729a: pink second, so
// that host and the second runner stay apart under deuteranopia.
func TestPaletteOrder(t *testing.T) {
	want := []string{"sky", "pink", "violet", "lime", "indigo", "orange", "teal"}
	if !slices.Equal(paletteOrder, want) {
		t.Errorf("paletteOrder = %v, want %v", paletteOrder, want)
	}
}

// TestHues checks that every hue's classes are complete and name that hue,
// and that the palette only uses known hues.
func TestHues(t *testing.T) {
	for name, c := range hues {
		if c.Hue != name {
			t.Errorf("%s: Hue = %q", name, c.Hue)
		}
		for _, cls := range []string{c.Active, c.Inactive, c.InactiveText, c.Text, c.Stroke, c.Border} {
			if !strings.Contains(cls, "-"+name+"-") {
				t.Errorf("%s: class %q is of another hue", name, cls)
			}
		}
	}
	for _, h := range paletteOrder {
		if _, ok := hues[h]; !ok {
			t.Errorf("palette hue %q is unknown", h)
		}
	}
	if paletteOrder[0] != hostHue {
		t.Errorf("palette starts with %q, want host's %q", paletteOrder[0], hostHue)
	}
}

func TestPromptSection(t *testing.T) {
	c, err := Parse([]byte(devvm), home)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, tc := range []struct {
		name    string
		allowed []string
		def     string
	}{
		{"devvm default", []string{"host", "devvm"}, "devvm"},
		{"host default, all three", []string{"otherproj-vm", "devvm", "host"}, "host"},
		{"only host", []string{"host"}, "host"},
		{"not configured left out", []string{"gone", "host"}, "host"},
		{"none configured", []string{"gone"}, "gone"},
		{"default not configured", []string{"gone", "devvm", "host"}, "gone"},
	} {
		b.WriteString("# " + tc.name + "\n" + c.PromptSection(tc.allowed, tc.def) + "\n")
	}
	b.WriteString("# no runners.json\n" + Default().PromptSection([]string{"host"}, "host"))
	golden(t, "prompt.golden", b.String())
}

func TestWarnings(t *testing.T) {
	in := `{"runners": {
  "devvm": {"type": "ssh",
    "start": ["~/.config/thoughttree/runners/devvm-start"],
    "stop": ["~/dev/project/vm/bin/sandbox", "stop"],
    "connect": ["ssh", "-o", "UserKnownHostsFile=~/dev/project/kh", "-F", "~/dev/project/x/../ssh_config", "dev@h"]},
  "bad": {"type": "ssh", "start": ["sh", "~/dev/project/vm/start.sh"], "stop": ["~/dev/project"], "connect": ["~/dev/projects/ssh"],
    "claude": ["~/dev/project/claude"]},
  "local": {"type": "host", "claude": ["~/dev/project/nagent", "{workdir}"]}
}, "vm_shares": {"dirs": ["~/dev/project/"], "allow": ["~/dev/project/vm/bin/sandbox"]}}`
	c, err := Parse([]byte(in), home)
	if err != nil {
		t.Fatal(err)
	}
	got := c.Warnings()
	want := []string{
		`runner "devvm": connect runs /home/u/dev/project/kh, which is inside the share /home/u/dev/project that a VM can write; the host should not run files from it`,
		`runner "devvm": connect runs /home/u/dev/project/ssh_config, which is inside the share /home/u/dev/project that a VM can write; the host should not run files from it`,
		`runner "bad": start runs /home/u/dev/project/vm/start.sh, which is inside the share /home/u/dev/project that a VM can write; the host should not run files from it`,
		`runner "bad": stop runs /home/u/dev/project, which is inside the share /home/u/dev/project that a VM can write; the host should not run files from it`,
		`runner "local": claude runs /home/u/dev/project/nagent, which is inside the share /home/u/dev/project that a VM can write; the host should not run files from it`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("warnings =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Without vm_shares, nothing is checked.
	c.VMShares = VMShares{}
	if w := c.Warnings(); len(w) != 0 {
		t.Errorf("without vm_shares: %v", w)
	}
	for _, s := range []string{`{"dirs": ["dev/project"]}`, `{"allow": ["bin/sandbox"]}`, `{"dir": []}`} {
		if _, err := Parse([]byte(`{"vm_shares": `+s+`}`), home); err == nil {
			t.Errorf("vm_shares %s: no error", s)
		}
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs (go test -update rewrites it):\n--- got\n%s\n--- want\n%s", path, got, want)
	}
}

// Runners of type host: several, each with its own command. Tools are
// approved only where the file says so, or where the app's launcher applies.
func TestHostRunners(t *testing.T) {
	parse := func(in string) *Config {
		t.Helper()
		c, err := Parse([]byte(in), home)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := parse(`{"runners": {
  "auto": {"type": "host", "description": "no sandbox", "use_for": "git push", "claude": ["claude", "--permission-mode", "auto"]},
  "host": {"type": "host", "claude": ["~/bin/nagent", "{workdir}"], "approve_tools": true}
}}`)
	rs := c.Runners()
	if len(rs) != 2 || rs[0].Name != "host" || rs[1].Name != "auto" {
		t.Fatalf("runners = %+v", rs)
	}
	h, a := rs[0], rs[1]
	if got, want := h.HostCommand("/work"), []string{"/home/u/bin/nagent", "/work"}; !reflect.DeepEqual(got, want) || !h.ApproveTools {
		t.Errorf("host: command %q, approve %v; want %q, true", got, h.ApproveTools, want)
	}
	if h.Color.Hue != "sky" || strings.Contains(h.Description, "sandbox") {
		t.Errorf("host = %+v; want sky and no claim of a sandbox", h)
	}
	if got, want := a.HostCommand("/work"), []string{"claude", "--permission-mode", "auto"}; !reflect.DeepEqual(got, want) || a.ApproveTools {
		t.Errorf("auto: command %q, approve %v; want %q, false", got, a.ApproveTools, want)
	}
	if a.Type != TypeHost || a.UseFor != "git push" || a.Color.Hue == "sky" {
		t.Errorf("auto = %+v", a)
	}

	// Forgetting approve_tools leaves the check on.
	h, _ = parse(`{"runners": {"host": {"type": "host", "claude": ["claude"]}}}`).Get("host")
	if h.ApproveTools {
		t.Error("host with a claude command approves tools by default")
	}
	// As before: the app's launcher, with the tools approved.
	for _, in := range []string{`{}`, `{"runners": {"host": {"type": "host", "use_for": "research"}}}`} {
		h, _ = parse(in).Get("host")
		if h.HostCommand("/work") != nil || !h.ApproveTools || h.Description != "the user's machine, in its sandbox" {
			t.Errorf("%s: host = %+v", in, h)
		}
	}
}

func TestHelperSettings(t *testing.T) {
	c, err := Parse([]byte(`{"runners": {
		"host": {"type": "host", "max_helpers": 0},
		"auto": {"type": "host", "claude": ["claude"], "max_helper_depth": 2, "skills": false},
		"vm": {"type": "ssh", "start": ["a"], "connect": ["b"]}
	}}`), home)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name           string
		max, depth     int
		skills, starts bool
	}{{"host", 0, 1, true, false}, {"auto", 4, 2, false, true}, {"vm", 4, 1, true, true}} {
		r, _ := c.Get(tt.name)
		if r.MaxHelpers != tt.max || r.MaxHelperDepth != tt.depth || r.Skills != tt.skills || r.Helpers() != tt.starts {
			t.Errorf("%s = %+v", tt.name, r)
		}
	}
	if h, _ := Default().Get(HostName); !h.Helpers() || !h.Skills {
		t.Errorf("host without a file = %+v", h)
	}
	for _, field := range []string{"max_helpers", "max_helper_depth"} {
		_, err := Parse([]byte(`{"runners": {"host": {"type": "host", "`+field+`": -1}}}`), home)
		if err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("%s -1: %v", field, err)
		}
	}
}
