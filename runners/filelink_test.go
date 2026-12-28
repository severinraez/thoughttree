package runners

import (
	"strings"
	"testing"
)

func TestFileLinkTransform(t *testing.T) {
	if got := Default().FileLinkTransform; got != "zed://file{path}" {
		t.Errorf("default = %q", got)
	}
	c, err := Parse([]byte(`{
		"fileLinkTransform": "vscode://file{path}",
		"runners": {
			"pod": {"type": "ssh", "start": ["a"], "connect": ["b"], "fileLinkTransform": "zed://ssh/root@pod{path}"},
			"vm":  {"type": "ssh", "start": ["a"], "connect": ["b"]}
		}}`), home)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.FileLinkTransform.URL("/a%20b.go:1:2"); got != "vscode://file/a%20b.go:1:2" {
		t.Errorf("global: %q", got)
	}
	pod, _ := c.Get("pod")
	if got := pod.FileLinkTransform.URL("/a.go"); got != "zed://ssh/root@pod/a.go" {
		t.Errorf("pod: %q", got)
	}
	if vm, _ := c.Get("vm"); vm.FileLinkTransform != "" {
		t.Errorf("vm: %q, want none: it does not inherit the global one", vm.FileLinkTransform)
	}
}

func TestFileLinkTransformErrors(t *testing.T) {
	for _, tt := range []struct{ value, want string }{
		{"zed://file", "0 times"},
		{"zed://{path}{path}", "2 times"},
		{"{path}", "scheme"},
		{"/open{path}", "scheme"},
		{"JavaScript:open('{path}')", "script"},
		{"data:text/html,{path}", "script"},
		{" javascript:{path}", "spaces"},
		{`java\tscript:{path}`, "control"},
	} {
		for where, in := range map[string]string{
			"global": `{"fileLinkTransform": "` + tt.value + `"}`,
			"runner": `{"runners": {"pod": {"type": "ssh", "start": ["a"], "connect": ["b"], "fileLinkTransform": "` + tt.value + `"}}}`,
		} {
			_, err := Parse([]byte(in), home)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("%s %q: error %v, want one with %q", where, tt.value, err, tt.want)
			}
			if where == "runner" && err != nil && !strings.Contains(err.Error(), `"pod"`) {
				t.Errorf("%q: error %v does not name the runner", tt.value, err)
			}
		}
	}
	for _, in := range []string{
		`{"runners": {"host": {"type": "host", "fileLinkTransform": "zed://file{path}"}}}`,
		`{"runners": {"auto": {"type": "host", "claude": ["claude"], "fileLinkTransform": "zed://file{path}"}}}`,
	} {
		if _, err := Parse([]byte(in), home); err == nil || !strings.Contains(err.Error(), "only for type") {
			t.Errorf("%s: error %v", in, err)
		}
	}
}
