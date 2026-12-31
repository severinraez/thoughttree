package mcpserver

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// memoFiles is a subagent that moves memo texts with files.
type memoFiles struct {
	fileApp
	t   *testing.T
	dir string
}

func (mf memoFiles) write(text string) string {
	mf.t.Helper()
	p := filepath.Join(mf.dir, "it's a memo.md")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		mf.t.Fatal(err)
	}
	return p
}

// command calls a tool that returns a command.
func (mf memoFiles) command(tool string, args map[string]any) string {
	mf.t.Helper()
	if tool != "get_file" {
		args["status"], args["summary"], args["input_ids"] = "answer", "s", []string{}
		if args["changes"] == nil {
			args["minor"] = true
		}
	}
	var out command
	if res := call(mf.t, mf.sub, tool, args, &out); res.IsError || out.Command == "" {
		mf.t.Fatalf("%s: %s", tool, text(res))
	}
	return out.Command
}

func (mf memoFiles) run(command string) (string, error) {
	mf.t.Helper()
	return shell(mf.t, mf.socket, mf.dir, command)
}

func (mf memoFiles) memo(id string) store.Memo {
	mf.t.Helper()
	ms, err := mf.a.Memos(mf.idea.ID)
	if err != nil {
		mf.t.Fatal(err)
	}
	for _, m := range ms {
		if m.ID == id {
			return m
		}
	}
	mf.t.Fatalf("no memo %s", id)
	return store.Memo{}
}

func TestMemoFiles(t *testing.T) {
	mf := memoFiles{fileSetup(t), t, t.TempDir()}
	const doc = "# Doors\n\nOak, [see](#nowhere).\n\n```\n\"a\" \\ $x\n```\n\n"

	// Nothing is created before the file arrives, or by one that is refused.
	create := mf.command("create_memo", map[string]any{"title": "Doors", "link_to": []string{}, "content_file": mf.write(doc),
		"changes": []change{{Heading: "Doors", Note: "all of them"}}})
	for name, bad := range map[string]string{"not UTF-8": "\xff\xfe", "empty": " \n", "no heading": "Doors", "larger than 1 MB": strings.Repeat("x", 1<<20+1)} {
		mf.write(bad)
		if out, err := mf.run(create); err == nil || !strings.Contains(out, name) {
			t.Errorf("%s: %q, %v", name, out, err)
		}
	}
	if ms, _ := mf.a.Memos(mf.idea.ID); len(ms) != 0 {
		t.Fatalf("memos before the upload: %+v", ms)
	}
	mf.write(doc)
	out, err := mf.run(create)
	found := regexp.MustCompile(`^Created memo ([0-9a-f]{8}), now at version 1\.\nWarning: .*nowhere`).FindStringSubmatch(out)
	if err != nil || found == nil {
		t.Fatalf("create: %q, %v", out, err)
	}
	id := found[1]
	if m := mf.memo(id); m.Content != doc || m.Title != "Doors" || m.Status != "answer" {
		t.Errorf("created %+v", m)
	}
	if out, err := mf.run(create); err == nil {
		t.Errorf("the command worked twice: %q", out)
	}

	// The download is the text byte for byte.
	saved, err := mf.run(mf.command("get_file", map[string]any{"memo_id": id}))
	if b, rerr := os.ReadFile(saved); err != nil || rerr != nil || string(b) != doc || filepath.Base(saved) != "memo-"+id+"-v1.md" {
		t.Errorf("downloaded %q to %q, %v, %v", b, saved, err, rerr)
	}

	// An input since the version is no conflict, a changed text is one: also
	// if it changed between the call and the upload.
	if err := mf.a.Input(mf.idea.ID, id, "", "Nice", nil); err != nil {
		t.Fatal(err)
	}
	if v := mf.memo(id).Version; v <= 1 {
		t.Fatalf("version %d after an input", v)
	}
	args := func(version int) map[string]any {
		return map[string]any{"memo_id": id, "version": version, "content_file": mf.write("# Gates\n")}
	}
	if out, err := mf.run(mf.command("update_memo", args(1))); err != nil || !strings.HasPrefix(out, "Updated memo "+id) {
		t.Fatalf("update after an input: %q, %v", out, err)
	}
	m := mf.memo(id)
	if m.Content != "# Gates\n" || len(m.Inputs) != 1 {
		t.Errorf("updated %+v", m)
	}
	late := mf.command("update_memo", args(m.Version))
	if res := call(t, mf.sub, "edit_memo", map[string]any{"memo_id": id, "edits": []replacement{{Old: "Gates", New: "Fences"}}, "status": "answer", "summary": "s", "input_ids": []string{}, "minor": true}, nil); res.IsError {
		t.Fatal(text(res))
	}
	if out, err := mf.run(late); err == nil || !strings.Contains(out, "get_file") {
		t.Errorf("update of a text changed meanwhile: %q, %v", out, err)
	}
	if got := mf.memo(id).Content; got != "# Fences\n" {
		t.Errorf("content %q", got)
	}

	// What is wrong without the text is refused at once.
	base := map[string]any{"status": "answer", "summary": "s", "input_ids": []string{}, "minor": true, "content_file": "/a.md"}
	for name, tt := range map[string]struct {
		tool string
		args map[string]any
		want string
	}{
		"old version":  {"update_memo", map[string]any{"memo_id": id, "version": 1}, "changed"},
		"both":         {"update_memo", map[string]any{"memo_id": id, "version": 1, "content": "x"}, "not both"},
		"create both":  {"create_memo", map[string]any{"title": "t", "link_to": []string{}, "content": "x"}, "not both"},
		"neither":      {"create_memo", map[string]any{"title": "t", "link_to": []string{}, "content_file": ""}, "content_file"},
		"unknown link": {"create_memo", map[string]any{"title": "t", "link_to": []string{"00000000"}}, "link_to"},
		"no changes":   {"create_memo", map[string]any{"title": "t", "link_to": []string{}, "minor": false}, "changes"},
		"no status":    {"create_memo", map[string]any{"title": "t", "link_to": []string{}, "status": ""}, "status"},
	} {
		a := map[string]any{}
		for k, v := range base {
			a[k] = v
		}
		for k, v := range tt.args {
			a[k] = v
		}
		if res := call(t, mf.sub, tt.tool, a, nil); !res.IsError || !strings.Contains(text(res), tt.want) {
			t.Errorf("%s: IsError %v, %q", name, res.IsError, text(res))
		}
	}
	if res := call(t, mf.sub, "get_file", map[string]any{}, nil); !res.IsError {
		t.Error("get_file without name and memo_id worked")
	}
}

// Whether an upload or another change comes first, neither is lost silently.
func TestMemoFileRace(t *testing.T) {
	mf := memoFiles{fileSetup(t), t, t.TempDir()}
	var made createMemoOutput
	rep := func(args map[string]any) map[string]any {
		args["status"], args["summary"], args["input_ids"], args["minor"] = "answer", "s", []string{}, true
		return args
	}
	call(t, mf.sub, "create_memo", rep(map[string]any{"title": "t", "content": "x", "link_to": []string{}}), &made)
	upload := make([]string, 8)
	for i := range upload {
		upload[i] = mf.command("update_memo", map[string]any{"memo_id": made.MemoID, "version": 1, "content_file": mf.write("new")})
	}
	won := make(chan bool)
	for _, cmd := range upload {
		code := cmd[strings.LastIndex(cmd, "/")+1:]
		go func() {
			tr, err := mf.a.StartTransfer(code, true)
			if err == nil {
				_, err = mf.a.FinishUpload(tr, []byte("text of "+code))
			}
			won <- err == nil
		}()
	}
	n := 0
	for range upload {
		if <-won {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d of the uploads based on the same version were stored, want 1", n)
	}
}
