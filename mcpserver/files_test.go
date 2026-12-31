package mcpserver

import (
	"bytes"
	"image"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/store"
)

// shell runs a command from a file tool as an agent would. The app listens on
// the socket: the sandbox agents test in blocks most ports.
func shell(t *testing.T, socket, dir, command string) (string, error) {
	t.Helper()
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	cmd := exec.Command("bash", "-c", command+" --unix-socket "+socket)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TMPDIR="+dir, "http_proxy=http://127.0.0.1:1") // a proxy that would not work
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

type fileApp struct {
	a            *app.App
	idea         store.Idea
	h            http.Handler
	control, sub *mcp.ClientSession // sub has Bash
	socket       string
}

func fileSetup(t *testing.T) fileApp {
	t.Helper()
	a, f, h, idea := setup(t)
	f.hold = "keep working" // only a working agent may write memos
	control := connect(t, h, f.token(t, 0))
	call(t, control, "spawn_agent", map[string]any{"result_in": "new", "task": "t", "note": f.hold, "tools": []string{"Bash"}}, nil)
	sub := connect(t, h, f.token(t, 1))
	dir, err := os.MkdirTemp("", "tt") // t.TempDir may be too long for a socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return fileApp{a, idea, h, control, sub, socket}
}

type command struct {
	Size    int
	Command string
}

// A subagent uploads a file with curl, gets a link, and downloads the file
// again; each command works once.
func TestFiles(t *testing.T) {
	fa := fileSetup(t)
	control, sub, idea := fa.control, fa.sub, fa.idea
	dir := t.TempDir()
	want := bytes.Repeat([]byte("a line\n"), 300_000) // over 1 MB, where curl asks before it sends
	const name = "it's {a} [1-2] $x.log"
	if err := os.WriteFile(filepath.Join(dir, name), want, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{name, filepath.Join(dir, name)} {
		var up command
		if res := call(t, sub, "add_file", map[string]any{"path": p}, &up); res.IsError {
			t.Fatalf("add_file: %s", text(res))
		}
		link, err := shell(t, fa.socket, dir, up.Command)
		m := regexp.MustCompile(`^\[it_s__a___1-2___x\.log\]\((/ideas/` + idea.ID + `/files/[0-9a-f]{8}-it_s__a___1-2___x\.log)\)$`).FindStringSubmatch(link)
		if err != nil || m == nil {
			t.Fatalf("%s\nprinted %q, %v", up.Command, link, err)
		}
		if got, err := fa.a.File(idea.ID, path.Base(m[1])); err != nil || !bytes.Equal(got, want) {
			t.Errorf("stored %d bytes, %v; want %d", len(got), err, len(want))
		}
		if out, err := shell(t, fa.socket, dir, up.Command); err == nil || !strings.Contains(out, "works once") {
			t.Errorf("second upload: %q, %v", out, err)
		}

		for _, arg := range []string{path.Base(m[1]), m[1]} {
			var down command
			if res := call(t, sub, "get_file", map[string]any{"name": arg}, &down); res.IsError || down.Size != len(want) {
				t.Fatalf("get_file: size %d, %s", down.Size, text(res))
			}
			saved, err := shell(t, fa.socket, dir, down.Command)
			if err != nil || filepath.Dir(saved) != dir {
				t.Fatalf("%s\nprinted %q, %v", down.Command, saved, err)
			}
			if got, err := os.ReadFile(saved); err != nil || !bytes.Equal(got, want) {
				t.Errorf("downloaded %d bytes, %v; want %d", len(got), err, len(want))
			}
			if out, err := shell(t, fa.socket, dir, down.Command); err == nil {
				t.Errorf("second download succeeded: %q", out)
			}
		}
	}

	if res := call(t, sub, "get_file", map[string]any{"name": "00000000-a.log"}, nil); !res.IsError || !strings.Contains(text(res), "no file") {
		t.Errorf("get_file of a missing file: IsError %v, %q", res.IsError, text(res))
	}
	for _, p := range []string{"", "~/a.log", "$TMPDIR/a.log", "a\nb"} {
		if res := call(t, sub, "add_file", map[string]any{"path": p}, nil); !res.IsError {
			t.Errorf("add_file %q: %s", p, text(res))
		}
	}
	for _, tool := range []string{"add_image", "add_file", "get_file"} {
		if slices.Contains(toolNames(t, control), tool) {
			t.Errorf("the control agent has %s", tool)
		}
	}
}

// add_image stores images only. After a refusal the command can be run again,
// for example with the file corrected.
func TestAddImage(t *testing.T) {
	fa := fileSetup(t)
	sub, idea := fa.sub, fa.idea
	dir := t.TempDir()
	file := filepath.Join(dir, "door.png")
	write := func(b []byte) {
		t.Helper()
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var door bytes.Buffer
	if err := png.Encode(&door, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var up command
	if res := call(t, sub, "add_image", map[string]any{"path": file, "alt": "a [front] door"}, &up); res.IsError {
		t.Fatalf("add_image: %s", text(res))
	}
	write([]byte("hello"))
	if out, err := shell(t, fa.socket, dir, up.Command); err == nil || !strings.Contains(out, "not a PNG") {
		t.Errorf("text as image: %q, %v", out, err)
	}
	write(append(door.Bytes(), make([]byte, store.MaxImageSize)...))
	if out, err := shell(t, fa.socket, dir, up.Command); err == nil || !strings.Contains(out, "larger than 5 MB") {
		t.Errorf("large image: %q, %v", out, err)
	}
	write(door.Bytes())
	out, err := shell(t, fa.socket, dir, up.Command)
	if err != nil || !regexp.MustCompile(`^!\[a front door\]\(/ideas/`+idea.ID+`/images/[0-9a-f]{8}\.png\)$`).MatchString(out) {
		t.Errorf("%s\nprinted %q, %v", up.Command, out, err)
	}
}

// A code works only for its direction, and other paths and methods reach
// nothing without a token.
func TestFileCodes(t *testing.T) {
	fa := fileSetup(t)
	sub := fa.sub
	var up command
	call(t, sub, "add_file", map[string]any{"path": "a.log"}, &up)
	url := up.Command[strings.LastIndex(up.Command, "/mcp/files/"):]
	for _, tt := range []struct {
		method, url string
		want        int
	}{
		{"GET", url, http.StatusNotFound},
		{"POST", url, http.StatusMethodNotAllowed},
		{"PUT", "/mcp/files/x", http.StatusNotFound},
		{"GET", "/mcp/files/", http.StatusNotFound},
		{"GET", "/mcp", http.StatusUnauthorized},
		{"PUT", url, http.StatusOK}, // still valid after the above
	} {
		w := httptest.NewRecorder()
		fa.h.ServeHTTP(w, httptest.NewRequest(tt.method, tt.url, nil))
		if w.Code != tt.want {
			t.Errorf("%s %s: %d, want %d", tt.method, tt.url, w.Code, tt.want)
		}
	}
}

// An agent without Bash cannot run the commands, and is told so.
func TestFilesNeedBash(t *testing.T) {
	_, f, h, _ := setup(t)
	control := connect(t, h, f.token(t, 0))
	call(t, control, "spawn_agent", map[string]any{"result_in": "new", "task": "t", "note": "p", "tools": []string{"Read"}}, nil)
	sub := connect(t, h, f.token(t, 1))
	if res := call(t, sub, "add_file", map[string]any{"path": "a.log"}, nil); !res.IsError || !strings.Contains(text(res), "Bash") {
		t.Errorf("add_file without Bash: IsError %v, %q", res.IsError, text(res))
	}
}
