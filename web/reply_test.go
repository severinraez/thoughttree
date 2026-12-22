package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestReplies(t *testing.T) {
	now := time.Now()
	at := func(min int) time.Time { return now.Add(-time.Duration(min) * time.Minute) }
	memos := []store.Memo{{ID: "m1", Title: "Doors", Content: "## Which doors\n\nx"}, {ID: "m2", Title: "Windows"}}
	agents := []store.AgentRecord{
		{ID: "c", Role: store.RoleControl, Status: store.StatusRunning, Current: &store.Message{Inputs: []string{"both", "new"}}},
		{ID: "s", Role: store.RoleSubagent, Task: "Doors", Status: store.StatusRunning, Current: &store.Message{Inputs: []string{"both"}}, Queue: []store.Message{{Inputs: []string{"next"}}}},
		{ID: "p", Role: store.RoleSubagent, Task: "Paused", Status: store.StatusSuspended, Queue: []store.Message{{Inputs: []string{"paused"}}}},
	}
	change := func(min, turn int, memo string, inputs []string, notes ...store.ChangeNote) store.Activity {
		return store.Activity{Time: at(min), Turn: at(turn), MemoID: memo, Kind: store.ActivityUpdated, AgentID: "s", Role: store.RoleSubagent, Inputs: inputs, Notes: notes}
	}
	done := []string{"done"}
	acts := []store.Activity{
		change(50, 60, "m2", done), // minor, the only one to m2
		change(49, 60, "m1", done), // minor, then not
		change(48, 60, "m1", done, store.ChangeNote{Note: "first"}, store.ChangeNote{Chapter: "which-doors", Note: "draft"}),
		change(47, 60, "m1", done, store.ChangeNote{Chapter: "which-doors", Note: "oak"}), // same turn: replaces the draft
		change(30, 40, "m1", done, store.ChangeNote{Chapter: "gone", Note: "steel"}),
		change(29, 40, "xx", done, store.ChangeNote{Note: "memo gone"}),
		change(5, 6, "m1", []string{"both", "paused"}, store.ChangeNote{Note: "so far"}),
		{Time: at(4), MemoID: "m2", Kind: store.ActivityArchived, AgentID: "c", Role: store.RoleControl, Inputs: []string{"archive"}},
	}
	end := func(id, kind string, min int) store.InputProgress {
		return store.InputProgress{Time: at(min), InputID: id, Kind: kind, AgentID: "s", Role: store.RoleSubagent}
	}
	progress := []store.InputProgress{
		end("done", store.InputSent, 61), end("done", store.InputFinished, 28), end("none", store.InputFinished, 20),
		end("stopped", store.InputStopped, 10), end("new", store.InputSent, 1),
	}
	r := newReplies(acts, progress, memos, agents, store.Unread{"m1": {Version: 1}}, nil, now)

	describe := func(id, here string) string {
		v, _ := r.to(id, here)
		var parts []string
		for _, l := range v.Lines {
			parts = append(parts, l.Memo.ID+"/"+l.Memo.Chapter+":"+l.Note+flag(l.Here, "(here)")+flag(l.Unread, "(unread)"))
		}
		for _, a := range v.Agents {
			parts = append(parts, "@"+a.ID+flag(a.Running, "*"))
		}
		return strings.Join(append(parts, strings.TrimSpace(v.Done+" "+v.When)), " | ")
	}
	for _, tt := range []struct{ input, here, want string }{
		{"done", "m1", "m2/: | m1/:first(here) | m1/which-doors:oak(here) | m1/:steel(here) | @s | answered 28 min ago"},
		{"none", "", "@s | finished 20 min ago"},
		{"stopped", "", "@s | stopped 10 min ago"},
		{"both", "", "m1/:so far(unread) | @s* | "},  // the control agent passed it on
		{"new", "", "@c* | "},                        // only the control agent has it
		{"next", "", "@s* | "},                       // waits for the agent
		{"paused", "", "m1/:so far(unread) | @s | "}, // not answered, and nobody is at work
		{"archive", "", "m2/:Archived | @c | answered 4 min ago"},
		{"old", "", ""}, // from before replies
	} {
		if got := describe(tt.input, tt.here); got != tt.want {
			t.Errorf("%s in %q:\n got %q\nwant %q", tt.input, tt.here, got, tt.want)
		}
	}
	if v, _ := r.to("old", ""); v.Any() {
		t.Error("an old input has a reply")
	}
}

func TestUpdatesRows(t *testing.T) {
	now := time.Now()
	at := func(min int) time.Time { return now.Add(-time.Duration(min) * time.Minute) }
	idea := store.Idea{Inputs: []store.Input{{ID: "i1", Text: "old but answered late", Time: at(90)}}}
	memos := []store.Memo{{ID: "m1", Title: "Doors", Content: "## Oak\n\n## Steel", Inputs: []store.Input{{ID: "i2", Text: "newer", Time: at(20)}}}}
	act := func(min int, inputs []string, notes ...store.ChangeNote) store.Activity {
		return store.Activity{Time: at(min), MemoID: "m1", Kind: store.ActivityUpdated, AgentID: "s", Role: store.RoleSubagent, Inputs: inputs, Notes: notes}
	}
	acts := []store.Activity{
		act(30, nil),
		act(10, []string{"i1"}, store.ChangeNote{Chapter: "oak", Note: "Dearer"}),
		act(9, []string{"i1"}, store.ChangeNote{Chapter: "steel", Note: "Cheaper"}),
		act(8, []string{"unknown"}, store.ChangeNote{Chapter: "steel", Note: "Again"}),
	}
	v := newUpdatesView(idea, acts, memos, newReplies(acts, nil, memos, nil, nil, nil, now))
	var got []string
	for _, r := range v.Rows {
		s := r.Kind
		if r.Input != nil {
			s += " " + r.Input.When
		} else {
			s += " " + r.Change.Label + " " + r.Change.When + " " + r.Change.Memo.Chapter
			for _, n := range r.Change.Notes {
				s += ", " + n.Memo.Chapter + ":" + n.Note
			}
		}
		got = append(got, strings.TrimSpace(s))
	}
	want := []string{
		"own updated 8 min ago steel, :Again",
		"input 1 h ago",
		"linked updated 2× 9 min ago , oak:Dearer, steel:Cheaper",
		"input 20 min ago",
		"own updated 30 min ago",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestReplyOnPage(t *testing.T) {
	b := houseBackend()
	m := &b.memos["i1"][0]
	m.Content = "## Oak doors\n\nx"
	m.Inputs = []store.Input{{ID: "in1", Text: "which *doors*?", Time: time.Now().Add(-time.Hour)}}
	b.activities = []store.Activity{{Time: time.Now(), MemoID: m.ID, Kind: store.ActivityUpdated, AgentID: "a1", Role: store.RoleControl,
		Status: store.MemoAnswer, Inputs: []string{"in1"}, Notes: []store.ChangeNote{{Chapter: "oak-doors", Note: "Oak & <b>steel</b>"}}}}
	rec := httptest.NewRecorder()
	Handler(b).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ideas/i1", nil))
	page := rec.Body.String()
	for _, want := range []string{
		"Oak &amp; &lt;b&gt;steel&lt;/b&gt;",
		`<a href="#` + m.ID + `/oak-doors" data-to-chapter="oak-doors"`,                          // in the memo
		`<a href="#` + m.ID + `/oak-doors" data-jump="` + m.ID + `" data-to-chapter="oak-doors"`, // in the sidebar
		"asked 1 h ago", `data-row="linked"`, `data-row="input"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
}
