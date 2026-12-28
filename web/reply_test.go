package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/runners"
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
		end("both", store.InputSent, 7), end("next", store.InputSent, 6), end("paused", store.InputSent, 7),
	}
	r := newReplies(acts, progress, memos, agents, runners.Default(), store.Unread{"m1": {Version: 1}}, nil, now)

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

// An input that an agent gets again as background is not worked on, and its
// reply stays. A card shows "working" for the inputs written on it.
func TestWorking(t *testing.T) {
	now := time.Now()
	in := func(ids ...string) (ins []store.Input) {
		for _, id := range ids {
			ins = append(ins, store.Input{ID: id})
		}
		return ins
	}
	memos := []store.Memo{
		{ID: "m1", Inputs: in("open", "answered", "merged", "old")},
		{ID: "m2", Inputs: in("late", "retried")},
		{ID: "m3"},
		{ID: "notes", Kind: store.KindNotes},
	}
	step := func(id, kind, role string) store.InputProgress {
		return store.InputProgress{Time: now, InputID: id, Kind: kind, Role: role}
	}
	progress := []store.InputProgress{
		step("open", store.InputSent, ""), step("idea", store.InputSent, ""),
		step("answered", store.InputSent, ""), step("answered", store.InputFinished, store.RoleControl),
		step("merged", store.InputSent, ""), step("merged", store.InputFinished, store.RoleSubagent), // without a change
		step("late", store.InputSent, ""), step("late", store.InputFinished, store.RoleControl), // the control agent waited for a free agent
		step("retried", store.InputSent, ""), step("retried", store.InputStopped, store.RoleSubagent),
	}
	acts := []store.Activity{{Time: now, MemoID: "m1", Kind: store.ActivityUpdated, AgentID: "x", Role: store.RoleSubagent, Inputs: []string{"answered"}}}
	msg := func(ids ...string) *store.Message { return &store.Message{Inputs: ids} }
	run := func(memo string, m *store.Message) store.AgentRecord {
		return store.AgentRecord{ID: "s", Role: store.RoleSubagent, Status: store.StatusRunning, MemoID: memo, Current: m}
	}
	control := store.AgentRecord{ID: "c", Role: store.RoleControl, Status: store.StatusRunning, Current: msg("idea"), Queue: []store.Message{*msg("open")}}
	read := run("", msg("idea"))
	read.Read = []store.Message{*msg("open")}
	suspended := run("m3", msg("open"))
	suspended.Status = store.StatusSuspended
	idle := run("m3", nil)
	idle.Status = store.StatusFinished
	for _, tt := range []struct {
		name  string
		agent store.AgentRecord
		want  string // the memos marked
	}{
		{"waits for the control agent", control, "m1"},
		{"read during the turn", read, "m1"},
		{"started for another memo", run("m3", msg("open")), "m1"},
		{"on the idea, started for a memo", run("m3", msg("idea")), "m3"},
		{"on the idea", run("", msg("idea")), ""},
		{"only a note", run("m3", msg()), "m3"},
		{"started for an agent memo", run("notes", msg("idea")), ""},
		{"background", run("m3", msg("idea", "answered", "merged", "old")), "m3"},
		{"passed on late", run("", msg("late")), "m2"},
		{"stopped before", run("", msg("retried")), "m2"},
		{"suspended", suspended, ""},
		{"done", idle, ""},
	} {
		r := newReplies(acts, progress, memos, []store.AgentRecord{tt.agent}, runners.Default(), nil, nil, now)
		p := ideaPage{}
		for _, m := range memos {
			p.Memos = append(p.Memos, memoView{ID: m.ID, Kind: m.Kind})
		}
		p.setWorking(r)
		var got []string
		for _, m := range p.Memos {
			if m.Working {
				got = append(got, m.ID)
			}
		}
		if s := strings.Join(got, " "); s != tt.want {
			t.Errorf("%s: %q marked, want %q", tt.name, s, tt.want)
		}
		if v, _ := r.to("answered", "m1"); v.Done != "answered" || len(v.Working) > 0 {
			t.Errorf("%s: reply to the background input: %q, %d at work", tt.name, v.Done, len(v.Working))
		}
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
	v := newUpdatesView(idea, acts, memos, newReplies(acts, nil, memos, nil, runners.Default(), nil, nil, now))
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

func TestStarters(t *testing.T) {
	b := houseBackend()
	ago := func(min int) time.Time { return time.Now().Add(-time.Duration(min) * time.Minute) }
	archived := ago(1)
	b.memos["i1"] = append(b.memos["i1"], store.Memo{ID: "m4", Title: "Old plan", ArchivedAt: archived,
		Inputs: []store.Input{{ID: "n4", Target: "Roof", Text: "build *this*", Time: ago(20)}}})
	act := func(memo, kind string, inputs ...string) store.Activity {
		return store.Activity{Time: ago(5), MemoID: memo, Kind: kind, AgentID: "a1", Role: store.RoleControl, Inputs: inputs}
	}
	b.activities = []store.Activity{
		act("m2", store.ActivityCreated, "n1", "n4", "unknown"),
		act("m2", store.ActivityUpdated, "n2"), // an update starts nothing
		act("m3", store.ActivityUpdated, "n1"), // created before it was recorded
	}
	page := get(t, Handler(b), "/ideas/i1").Body.String()

	if n := strings.Count(page, "<li data-starter="); n != 2 {
		t.Errorf("the page has %d starters, want 2", n)
	}
	_, card, _ := strings.Cut(page, `<article id="m2"`)
	card, _, _ = strings.Cut(card, "</article>")
	first, second, ok := strings.Cut(card, `<li data-starter="n4"`)
	if !ok || !strings.Contains(first, `<li data-starter="n1"`) {
		t.Fatalf("memo m2 does not show n1, then n4:\n%s", card)
	}
	for _, want := range []string{"on the idea", "What does a house need?", "30 min ago"} {
		if !strings.Contains(first, want) {
			t.Errorf("the starter on the idea has no %q", want)
		}
	}
	for _, want := range []string{`data-archived-ref="m4"`, "Roof:", "build <em>this</em>", "20 min ago"} {
		if !strings.Contains(second, want) {
			t.Errorf("the starter on an archived memo has no %q", want)
		}
	}
	if strings.Contains(card, "data-input") {
		t.Error("a starter is marked as an input on the memo")
	}
}

func TestHideEarlier(t *testing.T) {
	inputs := func(working string, ids ...string) []inputView {
		var ins []inputView
		for _, id := range ids {
			in := inputView{ID: id}
			if id == working {
				in.Reply.Working = []agentChip{{ID: "s"}}
			}
			ins = append(ins, in)
		}
		return ins
	}
	for _, tt := range []struct {
		name     string
		starters []starterView
		inputs   []inputView
		want     string // the hidden ones
	}{
		{"none", nil, nil, ""},
		{"few", nil, inputs("", "a", "b", "c", "d"), ""},
		{"many", nil, inputs("", "a", "b", "c", "d", "e"), "ab"},
		{"one in progress", nil, inputs("a", "a", "b", "c", "d", "e", "f"), "bc"},
		{"few with a starter", []starterView{{inputView: inputView{ID: "s"}}}, inputs("", "a", "b", "c"), ""},
		{"many with a starter", []starterView{{inputView: inputView{ID: "s"}}}, inputs("", "a", "b", "c", "d"), "sa"},
	} {
		p := ideaPage{Memos: []memoView{{Starters: tt.starters, Inputs: tt.inputs}}}
		p.hideEarlier()
		got := ""
		for _, s := range p.Memos[0].Starters {
			if s.Earlier {
				got += s.ID
			}
		}
		for _, in := range p.Memos[0].Inputs {
			if in.Earlier {
				got += in.ID
			}
		}
		if got != tt.want || p.Memos[0].Earlier != len(tt.want) {
			t.Errorf("%s: hides %q, counts %d; want %q", tt.name, got, p.Memos[0].Earlier, tt.want)
		}
	}
}

func TestEarlierOnPage(t *testing.T) {
	b := houseBackend()
	m := &b.memos["i1"][0]
	m.Inputs = nil
	for _, id := range []string{"q1", "q2", "q3", "q4", "q5"} {
		m.Inputs = append(m.Inputs, store.Input{ID: id, Text: id, Time: time.Now()})
	}
	page := get(t, Handler(b), "/ideas/i1").Body.String()
	if n := strings.Count(page, `<li data-input class="hidden `); n != 2 || !strings.Contains(page, "Show all (2 earlier)") {
		t.Errorf("the page hides %d inputs, want 2, with a button to show them", n)
	}
}
