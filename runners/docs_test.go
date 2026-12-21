package runners

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// docBlock returns the only fenced code block in docs/runners.md that is in
// lang.
func docBlock(t *testing.T, lang string) string {
	t.Helper()
	b, err := os.ReadFile("../docs/runners.md")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(b), "\n```"+lang+"\n")
	if len(parts) != 2 {
		t.Fatalf("%d %s blocks in docs/runners.md, want 1", len(parts)-1, lang)
	}
	block, _, ok := strings.Cut(parts[1], "\n```")
	if !ok {
		t.Fatalf("the %s block does not end", lang)
	}
	return block + "\n"
}

// The documented runners.json is valid, warns about nothing, and its stop
// command names the VM that the documented start script starts.
func TestDocsConfig(t *testing.T) {
	c, err := Parse([]byte(docBlock(t, "json")), home)
	if err != nil {
		t.Fatal(err)
	}
	if w := c.Warnings(MeltShares, home); len(w) != 0 {
		t.Errorf("warnings: %v", w)
	}
	if h, _ := c.Get("host"); !h.ApproveTools || !slices.Equal(h.HostCommand("/work"), []string{home + "/dev/thoughttree/scripts/nagent", "/work"}) {
		t.Errorf("host = %+v", h)
	}
	if a, ok := c.Get("host-no-sandbox-auto"); !ok || a.ApproveTools || !slices.Equal(a.Claude, []string{"claude", "--permission-mode", "auto"}) {
		t.Errorf("host-no-sandbox-auto = %+v", a)
	}
	r, ok := c.Get("devvm")
	if !ok {
		t.Fatal("no devvm")
	}
	want := []string{"env", "SANDBOX_NAME=dev-vm", "SANDBOX_IP=192.168.100.2", "SANDBOX_MAC=52:54:00:00:02:01",
		home + "/dev/melt/dev-vm/bin/sandbox", "stop"}
	if !slices.Equal(r.Stop, want) {
		t.Errorf("stop = %q, want %q", r.Stop, want)
	}
}

// The documented start script, run with a fake virsh, sandbox and ssh: it
// says "started" only if the VM was off, whatever the locale, acts on the
// right VM, copies the binary once and keeps three.
func TestDocsStartScript(t *testing.T) {
	for _, tool := range []string{"sh", "gzip", "gunzip", "xargs"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	dir, home := t.TempDir(), t.TempDir()
	write := func(path, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(dir+"/start", docBlock(t, "sh"))
	// Like virsh: the state is translated unless LC_ALL is C.
	write(dir+"/bin/virsh", `#!/bin/sh
[ "$FAKE_STATE" = fail ] && exit 1
if [ "$LC_ALL" = C ]; then echo "$FAKE_STATE"; elif [ "$FAKE_STATE" = running ]; then echo laufend; else echo ausgeschaltet; fi
echo
`)
	// ssh runs the remote command, its last argument, here.
	write(dir+"/bin/ssh", "#!/bin/sh\nfor cmd; do :; done\ncd \"$HOME\" && exec sh -c \"$cmd\"\n")
	write(home+"/dev/melt/dev-vm/bin/sandbox", `#!/bin/sh
echo "$SANDBOX_NAME $SANDBOX_IP $SANDBOX_MAC $*" >> "$HOME/sandbox.log"
echo "==> Ready."
`)
	write(dir+"/app", "the binary")

	run := func(state, hash string) string {
		t.Helper()
		cmd := exec.Command(dir+"/start", dir+"/app", hash)
		cmd.Env = append(os.Environ(), "HOME="+home, "PATH="+dir+"/bin:"+os.Getenv("PATH"),
			"FAKE_STATE="+state, "LC_ALL=", "LANG=de_DE.UTF-8")
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("%s: %v\n%s", state, err, stderr.String())
		}
		return stdout.String()
	}
	for _, tc := range []struct{ state, want string }{
		{"shut off", "started\n"},
		{"running", ""},
		{"fail", ""}, // unknown: rather leave the VM running
	} {
		if got := run(tc.state, "h0"); got != tc.want {
			t.Errorf("VM %s: stdout %q, want %q", tc.state, got, tc.want)
		}
	}
	b, err := os.ReadFile(home + "/sandbox.log")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Repeat("dev-vm 192.168.100.2 52:54:00:00:02:01 start\n", 3); string(b) != want {
		t.Errorf("bin/sandbox was called as\n%swant\n%s", b, want)
	}

	cache := home + "/.cache/thoughttree"
	if b, err := os.ReadFile(cache + "/runner-h0"); err != nil || string(b) != "the binary" {
		t.Errorf("the copy: %q, %v", b, err)
	}
	// Older copies, h0 the oldest: a start with it keeps it all the same.
	for i, h := range []string{"h0", "h1", "h2", "h3"} {
		p := cache + "/runner-" + h
		write(p, "old "+h)
		at := time.Now().Add(time.Duration(i-10) * time.Hour)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	run("running", "h0")
	left, err := filepath.Glob(cache + "/*")
	if err != nil {
		t.Fatal(err)
	}
	for i := range left {
		left[i] = filepath.Base(left[i])
	}
	if want := []string{"runner-h0", "runner-h2", "runner-h3"}; !slices.Equal(left, want) {
		t.Errorf("after pruning: %q, want %q", left, want)
	}
	if b, _ := os.ReadFile(cache + "/runner-h0"); string(b) != "old h0" {
		t.Errorf("runner-h0 was copied again: %q", b)
	}
}
