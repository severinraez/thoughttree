package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// fakeBackend is an in-memory Backend that records the calls it gets.
type fakeBackend struct {
	mu           sync.Mutex
	ideas        []store.Idea
	memos        map[string][]store.Memo
	layouts      map[string]store.Layout
	agents       map[string][]store.AgentRecord
	inputs       []string                    // "idea/memo/target/text"; target "handover" for "Hand over first"
	options      store.InputOptions          // of the last input
	inputRunners []string                    // the runner chosen with each input
	runners      *runners.Config             // nil: host only
	files        map[string]store.Attachment // the files of the last message
	cancelled    []string                    // "idea/agent"
	handovers    []string                    // "idea/agent"
	forced       []string                    // "idea/agent"
	resetting    map[string]int              // idea → agents the reset waits for
	resetAgts    []string                    // idea
	pruned       []string                    // idea, or "idea/agent" for one
	prunable     map[string][]string         // idea → agents PruneAgents would drop
	resumed      []string                    // "idea/agent"
	left         []string                    // "idea/agent"
	blocked      map[string]string           // agent → why it cannot be resumed
	moved        []string                    // "idea/memo/x,y"
	archived     []string                    // "idea/memo"
	unarchived   []string                    // "idea/memo"
	links        []string                    // "link idea/a/b" or "unlink idea/a/b"
	resized      []string                    // "idea/memo/w,h"
	unread       store.Unread
	bookmarks    []string
	bookmarked   []string // calls of BookmarkMemo
	looks        []string
	looked       []string // calls of MarkLook
	highlights   store.Highlights
	highlighted  []string // calls of ChangeHighlights: "idea/memo/text-removed,…"
	activities   []store.Activity
	reads        []store.MemoRead
	cli          []store.CLISession
	cliCalls     []string // "rename idea/id=name", "remove idea/id", "add idea", "revoke idea/key"
	progress     []store.InputProgress
	seen         []string     // "idea/memo/version"
	reset        []string     // idea
	started      int          // calls of NewIdea
	created      []string     // user memos: "idea/x,y"
	err          error        // what NewIdea and Input return, if set
	st           *store.Store // has the images and files
	events       chan struct{}
	limits       agents.Limits
	limitsRead   time.Time // when limits were read
	calls        []agents.Call
	efforts      []string // "idea/role=level" or "idea/agent ID=level"
	settingsFake          // runner status and instructions, in settings_test.go

	transcript       []store.TranscriptEntry // of every agent; offsets count entries
	partial          *store.TranscriptEntry
	transcriptEvents chan struct{}

	helpers          map[string][]store.HelperRecord // by agent
	helperTranscript []store.TranscriptEntry         // of every helper
	background       map[string][]agents.Task        // by agent
	stoppedHelpers   []string                        // "idea/agent/helper"

	legend  map[string][]runners.IdeaRunner // idea → its legend
	stopped []string                        // runner names
	stopErr error                           // what StopRunner returns, if set
}

func (f *fakeBackend) IdeaRunnerStates(ideaID string) ([]runners.IdeaRunner, error) {
	return f.legend[ideaID], nil
}

func (f *fakeBackend) StopRunner(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopErr != nil {
		return f.stopErr
	}
	f.stopped = append(f.stopped, name)
	return nil
}

func (f *fakeBackend) Ideas() ([]store.Idea, error) { return f.ideas, nil }

func (f *fakeBackend) Idea(id string) (store.Idea, error) {
	for _, i := range f.ideas {
		if i.ID == id {
			return i, nil
		}
	}
	return store.Idea{}, fmt.Errorf("idea %s: %w", id, store.ErrNotFound)
}

func (f *fakeBackend) CanvasMemos(ideaID string) ([]store.Memo, error) { return f.memos[ideaID], nil }

func (f *fakeBackend) UserMemo(ideaID, memoID string) (store.UserMemo, error) {
	return f.st.UserMemo(ideaID, memoID)
}

func (f *fakeBackend) FreePlace(ideaID string, p store.Position) (store.Position, error) {
	return p, f.err
}

func (f *fakeBackend) CreateUserMemo(ideaID string, p store.Position) (store.UserMemo, error) {
	f.created = append(f.created, fmt.Sprintf("%s/%d,%d", ideaID, p.X, p.Y))
	return f.st.CreateUserMemo(ideaID)
}

func (f *fakeBackend) SaveUserMemo(ideaID, memoID string, version int, title, content string) (store.UserMemo, error) {
	return f.st.SaveUserMemo(ideaID, memoID, version, title, content)
}

func (f *fakeBackend) AddUpload(ideaID string, a store.Attachment) (string, error) {
	if a.Name == "" {
		return f.st.AddImage(ideaID, a.Data)
	}
	return f.st.AddFile(ideaID, a.Name, a.Data)
}

func (f *fakeBackend) Layout(ideaID string) (store.Layout, error) { return f.layouts[ideaID], nil }

func (f *fakeBackend) Agents(ideaID string) ([]store.AgentRecord, error) {
	return f.agents[ideaID], nil
}

func (f *fakeBackend) ContextBudget(role string) int {
	if role == store.RoleControl {
		return 250_000
	}
	return 400_000
}

func (f *fakeBackend) Limits() (agents.Limits, time.Time) { return f.limits, f.limitsRead }

func (f *fakeBackend) Calls(ideaID string) []agents.Call { return f.calls }

func (f *fakeBackend) NewIdea() (store.Idea, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return store.Idea{}, f.err
	}
	f.started++
	return store.Idea{ID: "new1", Title: store.UntitledIdea, Untitled: true}, nil
}

func (f *fakeBackend) InputWith(ideaID, memoID, target, text string, files map[string]store.Attachment, o store.InputOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	if o.Runner != "" {
		allowed, _, _ := f.ideaRunnersLocked(ideaID)
		if !slices.Contains(allowed, o.Runner) {
			return fmt.Errorf("%w: runner %q is not one of the runners this idea allows: %s", store.ErrRunnerNotAllowed, o.Runner, strings.Join(allowed, ", "))
		}
	}
	f.files, f.options = files, o
	if o.Handover {
		target = "handover"
	}
	f.inputs = append(f.inputs, ideaID+"/"+memoID+"/"+target+"/"+text)
	f.inputRunners = append(f.inputRunners, o.Runner)
	return nil
}

func (f *fakeBackend) IdeaRunners(ideaID string) ([]string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ideaRunnersLocked(ideaID)
}

// ideaRunnersLocked filters the idea's runners by the configuration, as the
// app does.
func (f *fakeBackend) ideaRunnersLocked(ideaID string) ([]string, string, error) {
	var r store.IdeaRunners
	for _, idea := range f.ideas {
		if idea.ID == ideaID {
			r = idea.Runners
		}
	}
	var allowed []string
	for _, run := range f.RunnerConfig().Runners() {
		if slices.Contains(r.AllowedOrHost(), run.Name) {
			allowed = append(allowed, run.Name)
		}
	}
	def := r.DefaultOrHost()
	if !slices.Contains(allowed, def) {
		def = ""
	}
	return allowed, def, nil
}

func (f *fakeBackend) RunnerConfig() *runners.Config {
	if f.runners == nil {
		return runners.Default()
	}
	return f.runners
}

func (f *fakeBackend) Image(ideaID, name string) (store.Image, error) {
	return f.st.Image(ideaID, name)
}

func (f *fakeBackend) File(ideaID, name string) ([]byte, error) { return f.st.File(ideaID, name) }

func (f *fakeBackend) FileInfo(ideaID, name string) (store.FileInfo, error) {
	return f.st.FileInfo(ideaID, name)
}

func (f *fakeBackend) HandOver(ideaID, agentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handovers = append(f.handovers, ideaID+"/"+agentID)
	return nil
}

func (f *fakeBackend) CancelAgent(ideaID, agentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = append(f.cancelled, ideaID+"/"+agentID)
	return nil
}

func (f *fakeBackend) ForceCancelAgent(ideaID, agentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forced = append(f.forced, ideaID+"/"+agentID)
	return nil
}

func (f *fakeBackend) ResetAgents(ideaID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resetAgts = append(f.resetAgts, ideaID)
	return nil
}

func (f *fakeBackend) PruneAgents(ideaID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pruned = append(f.pruned, ideaID)
	return nil
}

func (f *fakeBackend) PruneAgent(ideaID, agentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pruned = append(f.pruned, ideaID+"/"+agentID)
	return nil
}

func (f *fakeBackend) Prunable(ideaID string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prunable[ideaID]
}

func (f *fakeBackend) Resetting(ideaID string) (int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, ok := f.resetting[ideaID]
	return n, ok
}

func (f *fakeBackend) ResumeAgents(ideaID, agentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resumed = append(f.resumed, ideaID+"/"+agentID)
	return nil
}

func (f *fakeBackend) LeaveStopped(ideaID, agentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.left = append(f.left, ideaID+"/"+agentID)
	return nil
}

func (f *fakeBackend) CannotResume(ideaID, agentID string) string { return f.blocked[agentID] }

func (f *fakeBackend) MoveMemo(ideaID, memoID string, p store.Position) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.moved = append(f.moved, fmt.Sprintf("%s/%s/%d,%d", ideaID, memoID, p.X, p.Y))
	return nil
}

func (f *fakeBackend) ResizeMemo(ideaID, memoID string, size store.Size) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resized = append(f.resized, fmt.Sprintf("%s/%s/%d,%d", ideaID, memoID, size.W, size.H))
	return nil
}

func (f *fakeBackend) ArchiveMemo(ideaID, memoID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.ContainsFunc(f.memos[ideaID], func(m store.Memo) bool { return m.ID == memoID }) {
		return fmt.Errorf("memo %s: %w", memoID, store.ErrNotFound)
	}
	f.archived = append(f.archived, ideaID+"/"+memoID)
	return nil
}

func (f *fakeBackend) UnarchiveMemo(ideaID, memoID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.ContainsFunc(f.memos[ideaID], func(m store.Memo) bool { return m.ID == memoID }) {
		return fmt.Errorf("memo %s: %w", memoID, store.ErrNotFound)
	}
	f.unarchived = append(f.unarchived, ideaID+"/"+memoID)
	return nil
}

func (f *fakeBackend) Link(ideaID, a, b string) error   { return f.changeLink("link", ideaID, a, b) }
func (f *fakeBackend) Unlink(ideaID, a, b string) error { return f.changeLink("unlink", ideaID, a, b) }

func (f *fakeBackend) changeLink(verb, ideaID, a, b string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range []string{a, b} {
		if !slices.ContainsFunc(f.memos[ideaID], func(m store.Memo) bool { return m.ID == id }) {
			return fmt.Errorf("memo %s: %w", id, store.ErrNotFound)
		}
	}
	f.links = append(f.links, fmt.Sprintf("%s %s/%s/%s", verb, ideaID, a, b))
	return nil
}

func (f *fakeBackend) DeleteFile(ideaID, name string) error {
	return f.st.DeleteFile(ideaID, name, true)
}

func (f *fakeBackend) Unread(ideaID string) (store.Unread, error) { return f.unread, nil }

func (f *fakeBackend) InputProgress(ideaID string) ([]store.InputProgress, error) {
	return f.progress, nil
}

func (f *fakeBackend) Activities(ideaID string) ([]store.Activity, error) { return f.activities, nil }

func (f *fakeBackend) Reads(ideaID string) ([]store.MemoRead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reads), nil
}

func (f *fakeBackend) CLISessions(ideaID string) ([]store.CLISession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.cli), nil
}

func (f *fakeBackend) cliCall(call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cliCalls = append(f.cliCalls, call)
	return nil
}

func (f *fakeBackend) RenameCLISession(ideaID, id, name string) error {
	return f.cliCall("rename " + ideaID + "/" + id + "=" + name)
}
func (f *fakeBackend) RemoveCLISession(ideaID, id string) error {
	return f.cliCall("remove " + ideaID + "/" + id)
}
func (f *fakeBackend) AddCLIKey(ideaID, name string) (string, error) {
	return "claude mcp add <key>", f.cliCall("add " + ideaID + " " + name)
}
func (f *fakeBackend) RenameCLIKey(ideaID, keyID, name string) error {
	return f.cliCall("name " + ideaID + "/" + keyID + "=" + name)
}
func (f *fakeBackend) RevokeCLIKey(ideaID, keyID string) error {
	return f.cliCall("revoke " + ideaID + "/" + keyID)
}

func (f *fakeBackend) SeeMemo(ideaID, memoID string, version int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, fmt.Sprintf("%s/%s/%d", ideaID, memoID, version))
	return nil
}

func (f *fakeBackend) Bookmarks(ideaID string) ([]string, error) { return f.bookmarks, nil }

func (f *fakeBackend) BookmarkMemo(ideaID, memoID string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bookmarked = append(f.bookmarked, fmt.Sprintf("%s/%s/%v", ideaID, memoID, on))
	return nil
}

func (f *fakeBackend) Looks(ideaID string) ([]string, error) { return f.looks, nil }

func (f *fakeBackend) MarkLook(ideaID, memoID string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.looked = append(f.looked, fmt.Sprintf("%s/%s/%v", ideaID, memoID, on))
	return nil
}

func (f *fakeBackend) Highlights(ideaID string) (store.Highlights, error) { return f.highlights, nil }

func (f *fakeBackend) ChangeHighlights(ideaID, memoID string, add *store.Highlight, remove []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if add == nil {
		add = &store.Highlight{}
	}
	f.highlighted = append(f.highlighted, fmt.Sprintf("%s/%s/%s-%s", ideaID, memoID, add.Text, strings.Join(remove, ",")))
	return nil
}

func (f *fakeBackend) ResetLayout(ideaID string, keepSizes bool, columns int, heights map[string]int) (store.Layout, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reset = append(f.reset, fmt.Sprintf("%s %v %d %v", ideaID, keepSizes, columns, heights))
	if heights == nil {
		return nil, nil
	}
	return store.Layout{"m1": {X: 5, Y: 6, W: 500, H: 600}}, nil
}

func (f *fakeBackend) SetLayout(ideaID string, l store.Layout) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reset = append(f.reset, fmt.Sprintf("%s to %v", ideaID, l))
	return nil
}

func (f *fakeBackend) Subscribe(ideaID string) (<-chan struct{}, func()) {
	return f.events, func() {}
}

func (f *fakeBackend) Transcript(ideaID, agentID string, offset int64) ([]store.TranscriptEntry, *store.TranscriptEntry, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.transcript[offset:], f.partial, int64(len(f.transcript)), nil
}

func (f *fakeBackend) Helpers(ideaID, agentID string) ([]store.HelperRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.helpers[agentID]), nil
}

func (f *fakeBackend) BackgroundCommands(ideaID, agentID string) ([]agents.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.background[agentID]), nil
}

func (f *fakeBackend) HelperTranscript(ideaID, agentID, helperID string, offset int64) ([]store.TranscriptEntry, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.helperTranscript[offset:], int64(len(f.helperTranscript)), nil
}

func (f *fakeBackend) StopHelper(ideaID, agentID, helperID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stoppedHelpers = append(f.stoppedHelpers, ideaID+"/"+agentID+"/"+helperID)
	return nil
}

func (f *fakeBackend) SubscribeTranscript(ideaID, agentID string) (<-chan struct{}, func()) {
	return f.transcriptEvents, func() {}
}

// houseBackend returns a fake with one idea of three linked memos, a control
// agent and two subagents.
func houseBackend() *fakeBackend {
	now := time.Now()
	return &fakeBackend{
		ideas: []store.Idea{{
			ID: "i1", Title: "Building a house", Created: now.Add(-time.Hour),
			Inputs: []store.Input{{ID: "n1", Text: "What does a house need?", Time: now.Add(-30 * time.Minute)}},
		}},
		memos: map[string][]store.Memo{"i1": {
			{ID: "m1", Title: "What does a house need?",
				Content: "- Door\n- Window\n- Balcony\n\n<script>alert(1)</script>",
				Links:   []store.Link{{ID: "m2"}, {ID: "m3"}},
				Inputs:  []store.Input{{ID: "n2", Target: "Balcony", Text: "research alternatives", Time: now.Add(-2 * time.Minute)}}},
			{ID: "m2", Title: "Balcony alternatives",
				Content:   "Ways to get outdoor space:\n\n- **French balcony**\n- **Loggia**\n- **Roof terrace**",
				Status:    store.MemoWaitingForUser,
				Questions: []string{"Which **floor**?", "A roof?"},
				Links:     []store.Link{{ID: "m1"}}},
			{ID: "m3", Title: "Windows",
				Content: "| Frame | Cost |\n|---|---|\n| PVC | low |\n| Wood-alu | high |",
				Links:   []store.Link{{ID: "m1"}}},
		}},
		layouts: map[string]store.Layout{"i1": {"m1": {X: 0, Y: 0}, "m2": {X: 400, Y: 0}, "m3": {X: 400, Y: 480}}},
		agents: map[string][]store.AgentRecord{"i1": {
			{ID: "a1", IdeaID: "i1", Role: store.RoleControl, Status: store.StatusIdle,
				Tokens: 412_000, Context: 118_400, Result: "I asked a subagent to research **balcony alternatives**."},
			{ID: "a2", IdeaID: "i1", Role: store.RoleSubagent, Status: store.StatusFinished,
				Task: "List what a house needs", MemoID: "m1", Tokens: 14_500},
			{ID: "a3", IdeaID: "i1", Role: store.RoleSubagent, Status: store.StatusRunning,
				Task: "Research balcony alternatives", MemoID: "m2", Tokens: 38_200},
			{ID: "a4", IdeaID: "i1", Role: store.RoleSubagent, Status: store.StatusIdle,
				Task: "Waiting since the restart", Tokens: 100},
		}},
		events: make(chan struct{}),
	}
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

func post(t *testing.T, h http.Handler, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestIdeaPage(t *testing.T) {
	h := Handler(houseBackend())
	w := get(t, h, "/ideas/i1")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	body := w.Body.String()
	for _, want := range []string{
		"Building a house",
		`id="m2"`,
		"<strong>French balcony</strong>",
		"<table>",
		`href="#m2"`, // link chip
		"working",    // badge on m2
		"Balcony:",   // input target
		"2 min ago",  // relative time
		`action="/ideas/i1/inputs"`,
		` d="M `,
		"/static/live.js",
		`style="--x: 472; --y: 520; --w: 320"`, // m3: its position plus the padding
		"--card-h: 440px",
		`data-move="/ideas/i1/memos/m3/position"`,
		`data-resize="/ideas/i1/memos/m3/size"`,
		`data-from="m1" data-to="m3"`,
		`data-reset-url="/ideas/i1/layout/reset"`,
		`data-set-url="/ideas/i1/layout"`,
		`aria-label="Reset layout, keep sizes"`,
		`id="zoom-reset"`,
		`aria-label="Reset zoom"`, // these two buttons show only an icon
		`aria-label="Reset layout"`,
		"Maximise memo",
		"Maximise transcript",
		"Show the transcript in one column",
		`data-archive="/ideas/i1/memos/m3/archive"`,
		"waiting for you",   // m2's status, not as agents name it
		"Questions for you", // and its questions
		"<ol><li data-question><div data-question-text><p>Which <strong>floor</strong>?</p>",
		"<p>A roof?</p>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, "alert(1)") {
		t.Error("script in memo content was not stripped")
	}
}

// The session bar shows the current control agent, then the running agents,
// then the others, each group with the latest first.
func TestSessionOrder(t *testing.T) {
	now := time.Now()
	agent := func(id, role, status string, age int) store.AgentRecord {
		return store.AgentRecord{ID: id, IdeaID: "i1", Role: role, Status: status, Task: id,
			Updated: now.Add(-time.Duration(age) * time.Minute)}
	}
	b := &fakeBackend{
		ideas: []store.Idea{{ID: "i1", Title: "Idea"}},
		agents: map[string][]store.AgentRecord{"i1": { // oldest first
			agent("oldcontrol", store.RoleControl, store.StatusFinished, 8),
			agent("failed", store.RoleSubagent, store.StatusFailed, 5),
			agent("run1", store.RoleSubagent, store.StatusRunning, 4),
			agent("control", store.RoleControl, store.StatusIdle, 9),
			agent("idle", store.RoleSubagent, store.StatusIdle, 3),
			agent("run2", store.RoleSubagent, store.StatusRunning, 2),
		}},
	}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	var got []string
	for _, part := range strings.Split(body, `id="session-`)[1:] {
		id, _, _ := strings.Cut(part, `"`)
		if id != "tip" {
			got = append(got, id)
		}
	}
	want := "[control run2 run1 idle failed oldcontrol]"
	if fmt.Sprint(got) != want {
		t.Errorf("order %v, want %s", got, want)
	}
}

// A circle's gauge shows how much of the context budget is used. The budget
// depends on the agent's role.
func TestGauge(t *testing.T) {
	sub := func(id string, context int) store.AgentRecord {
		return store.AgentRecord{ID: id, IdeaID: "i1", Role: store.RoleSubagent, Status: store.StatusIdle, Task: id, Context: context}
	}
	control := sub("control", 125_000)
	control.Role = store.RoleControl
	b := &fakeBackend{
		ideas:  []store.Idea{{ID: "i1", Title: "Idea"}},
		agents: map[string][]store.AgentRecord{"i1": {control, sub("unused", 0), sub("half", 200_000), sub("near", 320_000), sub("over", 500_000)}},
	}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	for id, want := range map[string]struct {
		label, fill string // fill "" means no filled arc
		near        bool
	}{
		"control": {"125k of 250k", "135", false},
		"unused":  {"0 of 400k", "", false},
		"half":    {"200k of 400k", "135", false},
		"near":    {"320k of 400k", "216", true},
		"over":    {"500k of 400k", "270", true},
	} {
		_, circle, ok := strings.Cut(body, `id="session-`+id+`"`)
		if !ok {
			t.Errorf("no circle for %s", id)
			continue
		}
		circle, _, _ = strings.Cut(circle, "</button>")
		if !strings.Contains(circle, want.label) {
			t.Errorf("%s: label lacks %q", id, want.label)
		}
		if want.fill != "" && !strings.Contains(circle, `data-fill stroke-dasharray="`+want.fill+` 360"`) {
			t.Errorf("%s: arc not filled by %s:\n%s", id, want.fill, circle)
		}
		if want.fill == "" && strings.Contains(circle, "data-fill") {
			t.Errorf("%s: arc filled", id)
		}
		if strings.Contains(circle, "stroke-amber-500") != want.near {
			t.Errorf("%s: amber = %v, want %v", id, !want.near, want.near)
		}
	}
}

func TestEmptyIdea(t *testing.T) {
	b := &fakeBackend{ideas: []store.Idea{{ID: "i1", Title: "Empty"}}}
	w := get(t, Handler(b), "/ideas/i1")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Click anywhere to add a memo") || strings.Contains(w.Body.String(), `id="zoom-reset"`) {
		t.Fatalf("status %d, body lacks the empty state or has canvas tools:\n%s", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), `class="canvas-empty `) {
		t.Error("the empty canvas lacks the background of the others")
	}
	if page := get(t, Handler(houseBackend()), "/ideas/i1").Body.String(); strings.Contains(page, "Click anywhere to add a memo") {
		t.Error("an idea with memos has the hint for an empty one")
	}
}

func TestMissingIdea(t *testing.T) {
	if w := get(t, Handler(houseBackend()), "/ideas/nope"); w.Code != http.StatusNotFound {
		t.Errorf("status %d, want 404", w.Code)
	}
}

func TestRoot(t *testing.T) {
	w := get(t, Handler(houseBackend()), "/")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ideas/i1" {
		t.Errorf("got %d to %q", w.Code, w.Header().Get("Location"))
	}
	w = get(t, Handler(&fakeBackend{}), "/")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ideas/new1" {
		t.Errorf("no ideas: got %d to %q", w.Code, w.Header().Get("Location"))
	}
}

func TestNewIdea(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	if page := get(t, h, "/ideas/i1").Body.String(); !strings.Contains(page, `<form method="post" action="/ideas"><button type="submit"`) {
		t.Error("the settings lack the button for a new idea")
	}
	w := post(t, h, "/ideas", nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ideas/new1" || b.started != 1 {
		t.Errorf("got %d to %q, %d ideas", w.Code, w.Header().Get("Location"), b.started)
	}
}

func TestInput(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	w := post(t, h, "/ideas/i1/inputs", url.Values{"memo": {"m1"}, "target": {"Balcony"}, "text": {"more"}})
	if w.Code != http.StatusNoContent {
		t.Errorf("got %d: %s", w.Code, w.Body)
	}
	w = post(t, h, "/ideas/i1/inputs", url.Values{"text": {"idea-level"}})
	if w.Code != http.StatusNoContent {
		t.Errorf("idea input: got %d: %s", w.Code, w.Body)
	}
	want := []string{"i1/m1/Balcony/more", "i1///idea-level"}
	if fmt.Sprint(b.inputs) != fmt.Sprint(want) {
		t.Errorf("inputs %q, want %q", b.inputs, want)
	}
}

// Each memo and the idea have a composer. composer.ts needs its parts, and
// what the server takes.
func TestComposers(t *testing.T) {
	h := Handler(houseBackend())
	for _, tt := range []struct {
		path, kind string
		count      int
	}{
		{"/ideas/i1", "message", 5}, // three memos, the control agent and a new memo
	} {
		body := get(t, h, tt.path).Body.String()
		count := 0
		for _, form := range strings.Split(body, "<form")[1:] {
			form, _, _ = strings.Cut(form, "</form>")
			if strings.Contains(form, "/agents/reset") || strings.Contains(form, "/settings/") || strings.Contains(form, `action="/ideas"`) {
				continue
			}
			count++
			for _, want := range []string{
				`data-composer="` + tt.kind + `"`, `enctype="multipart/form-data"`,
				"data-editor", "data-placeholder=", "data-pick", "data-notice",
				`data-image-types="image/gif,image/jpeg,image/png,image/webp"`, `data-max-image-size="5242880"`, `data-max-files="10"`, `data-max-file-size="20971520"`,
			} {
				if !strings.Contains(form, want) {
					t.Errorf("%s: form lacks %s:\n<form%s", tt.path, want, form)
				}
			}
		}
		if count != tt.count {
			t.Errorf("%s: %d composers, want %d", tt.path, count, tt.count)
		}
	}
}

func TestCancel(t *testing.T) {
	b := houseBackend()
	w := post(t, Handler(b), "/ideas/i1/agents/a3/cancel", nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ideas/i1" {
		t.Errorf("got %d to %q", w.Code, w.Header().Get("Location"))
	}
	if len(b.cancelled) != 1 || b.cancelled[0] != "i1/a3" {
		t.Errorf("cancelled %q", b.cancelled)
	}
}

func TestMove(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	// The page works with positions on the canvas, which include its padding.
	w := post(t, h, "/ideas/i1/memos/m3/position", url.Values{"x": {"440"}, "y": {"30"}})
	if w.Code != http.StatusNoContent {
		t.Errorf("status %d, want 204", w.Code)
	}
	for _, form := range []url.Values{nil, {"x": {"1"}}, {"x": {"1.5"}, "y": {"2"}}} {
		if w := post(t, h, "/ideas/i1/memos/m3/position", form); w.Code != http.StatusBadRequest {
			t.Errorf("%v: status %d, want 400", form, w.Code)
		}
	}
	if want := []string{"i1/m3/368,-10"}; !slices.Equal(b.moved, want) {
		t.Errorf("moved %q, want %q", b.moved, want)
	}
}

func TestResize(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	w := post(t, h, "/ideas/i1/memos/m3/size", url.Values{"w": {"500"}, "h": {"30"}})
	if w.Code != http.StatusNoContent {
		t.Errorf("status %d, want 204", w.Code)
	}
	for _, form := range []url.Values{nil, {"w": {"1"}}, {"w": {"1.5"}, "h": {"2"}}} {
		if w := post(t, h, "/ideas/i1/memos/m3/size", form); w.Code != http.StatusBadRequest {
			t.Errorf("%v: status %d, want 400", form, w.Code)
		}
	}
	if want := []string{"i1/m3/500,30"}; !slices.Equal(b.resized, want) {
		t.Errorf("resized %q, want %q", b.resized, want)
	}
}

// A resized memo is drawn at its size, the canvas has room for it, and links
// start at its edge.
func TestResizedMemo(t *testing.T) {
	b := houseBackend()
	b.layouts["i1"] = store.Layout{"m1": {W: 500, H: 900}, "m2": {X: 700}, "m3": {X: 400, Y: 1000, W: 600, H: 800}}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	for _, want := range []string{
		`style="--x: 72; --y: 40; --w: 500; --h: 900"`,
		`style="--x: 772; --y: 40; --w: 320"`,
		"--canvas-w: 1172px; --canvas-h: 1920px",
		`d="M 572 62 C 672 62, 672 62, 772 62"`,      // m1 to m2, side by side
		`d="M 322 940 C 322 990, 772 990, 772 1040"`, // m1 to m3, below it: bottom edge to top edge
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
}

// Memos above and left of position 0 make the canvas begin there. The places of
// the others, and of the links, are the same as without them.
func TestMemoBeyondPosition0(t *testing.T) {
	b := houseBackend()
	b.layouts["i1"] = store.Layout{"m1": {}, "m2": {X: -300, Y: -500}, "m3": {X: 400, Y: 1000}}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	for _, want := range []string{
		`style="--x: 72; --y: 40; --w: 320"`,
		`style="--x: -228; --y: -460; --w: 320"`,
		"--canvas-w: 872px; --canvas-h: 1560px; --canvas-left: 300px; --canvas-top: 500px",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
	if w := post(t, Handler(b), "/ideas/i1/memos/m3/position", url.Values{"x": {"-10"}, "y": {"-60"}}); w.Code != http.StatusNoContent {
		t.Errorf("move: status %d", w.Code)
	}
	if want := []string{"i1/m3/-82,-100"}; !slices.Equal(b.moved, want) {
		t.Errorf("moved %q, want %q", b.moved, want)
	}
}

func TestResetLayout(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	if w := post(t, h, "/ideas/i1/layout/reset", nil); w.Code != http.StatusNoContent {
		t.Errorf("nothing changed: got %d", w.Code)
	}
	w := post(t, h, "/ideas/i1/layout/reset", url.Values{"heights": {`{"m1":170,"m2":440}`}, "width": {"1905"}})
	if w.Code != http.StatusOK {
		t.Errorf("got %d", w.Code)
	}
	post(t, h, "/ideas/i1/layout/reset", url.Values{"keep-sizes": {"1"}})
	// The answer undoes the reset.
	if w := post(t, h, "/ideas/i1/layout", url.Values{"layout": {w.Body.String()}}); w.Code != http.StatusNoContent {
		t.Errorf("undo: got %d", w.Code)
	}
	for _, bad := range []string{"", "null", "wide"} {
		if w := post(t, h, "/ideas/i1/layout", url.Values{"layout": {bad}}); w.Code != http.StatusBadRequest {
			t.Errorf("bad layout %q: got %d", bad, w.Code)
		}
	}
	if w := post(t, h, "/ideas/i1/layout/reset", url.Values{"heights": {"high"}}); w.Code != http.StatusBadRequest {
		t.Errorf("bad heights: got %d", w.Code)
	}
	if w := post(t, h, "/ideas/i1/layout/reset", url.Values{"width": {"wide"}}); w.Code != http.StatusBadRequest {
		t.Errorf("bad width: got %d", w.Code)
	}
	if want := []string{"i1 false 0 map[]", "i1 false 4 map[m1:170 m2:440]", "i1 true 0 map[]", "i1 to map[m1:{5 6 500 600}]"}; !slices.Equal(b.reset, want) {
		t.Errorf("reset %q; want %q", b.reset, want)
	}
}

// split.ts needs these parts of the page.
func TestSplitParts(t *testing.T) {
	r := httptest.NewRecorder()
	Handler(houseBackend()).ServeHTTP(r, httptest.NewRequest("GET", "/ideas/i1", nil))
	body := r.Body.String()
	for want, n := range map[string]int{
		`<template id="split-parts">`:      1,
		`<section data-area `:              1,
		`<div data-strip `:                 2,
		`<div data-divider `:               1,
		`id="split-m1" data-split-toggle `: 1,
		`title="Close the left area"`:      1,
		`title="Close the right area"`:     1,
	} {
		if got := strings.Count(body, want); got != n {
			t.Errorf("page contains %q %d times; want %d", want, got, n)
		}
	}
}

func TestBookmark(t *testing.T) {
	b := houseBackend()
	b.bookmarks = []string{"m2"}
	h := Handler(b)
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "/ideas/i1", nil))
	body := r.Body.String()
	if n := strings.Count(body, "data-bookmark-mark"); n != 1 {
		t.Errorf("%d memos are marked as bookmarked; want 1", n)
	}
	for _, want := range []string{
		`data-bookmark="/ideas/i1/memos/m1/bookmark" aria-pressed="false"`,
		`data-bookmark="/ideas/i1/memos/m2/bookmark" aria-pressed="true"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
	for _, tt := range []struct {
		on   string
		code int
	}{{"true", http.StatusNoContent}, {"false", http.StatusNoContent}, {"", http.StatusBadRequest}} {
		if w := post(t, h, "/ideas/i1/memos/m1/bookmark", url.Values{"on": {tt.on}}); w.Code != tt.code {
			t.Errorf("on=%q: got %d; want %d", tt.on, w.Code, tt.code)
		}
	}
	if want := []string{"i1/m1/true", "i1/m1/false"}; !slices.Equal(b.bookmarked, want) {
		t.Errorf("bookmarked %q; want %q", b.bookmarked, want)
	}
}

func TestLook(t *testing.T) {
	b := houseBackend()
	b.looks = []string{"m2"}
	h := Handler(b)
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "/ideas/i1", nil))
	body := r.Body.String()
	if n := strings.Count(body, "data-look-mark"); n != 1 {
		t.Errorf("%d memos are marked as \"have a look\"; want 1", n)
	}
	for _, want := range []string{
		`data-look-url="/ideas/i1/memos/m1/look" aria-pressed="false"`,
		`data-look-url="/ideas/i1/memos/m2/look" aria-pressed="true"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
	for _, tt := range []struct {
		on   string
		code int
	}{{"true", http.StatusNoContent}, {"false", http.StatusNoContent}, {"", http.StatusBadRequest}} {
		if w := post(t, h, "/ideas/i1/memos/m1/look", url.Values{"on": {tt.on}}); w.Code != tt.code {
			t.Errorf("on=%q: got %d; want %d", tt.on, w.Code, tt.code)
		}
	}
	if want := []string{"i1/m1/true", "i1/m1/false"}; !slices.Equal(b.looked, want) {
		t.Errorf("marked %q; want %q", b.looked, want)
	}
}

func TestEvents(t *testing.T) {
	b := houseBackend()
	ctx, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequest("GET", "/ideas/i1/events", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		Handler(b).ServeHTTP(w, r)
		close(done)
	}()

	// The channel is unbuffered, so once the send returns the handler has
	// the event and writes it before it looks at the context again.
	select {
	case b.events <- struct{}{}:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not receive the event")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not stop after the request was cancelled")
	}

	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type %q", ct)
	}
	if !strings.Contains(w.Body.String(), "event: change\ndata: {}\n\n") {
		t.Errorf("no change event in %q", w.Body)
	}
}

func TestArchive(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	if w := post(t, h, "/ideas/i1/memos/m3/archive", nil); w.Code != http.StatusNoContent {
		t.Errorf("status %d, want 204", w.Code)
	}
	if w := post(t, h, "/ideas/i1/memos/nope/archive", nil); w.Code != http.StatusNotFound {
		t.Errorf("unknown memo: status %d, want 404", w.Code)
	}
	if want := []string{"i1/m3"}; !slices.Equal(b.archived, want) {
		t.Errorf("archived %q, want %q", b.archived, want)
	}
}

func TestMarkdown(t *testing.T) {
	h := Handler(houseBackend())
	w := get(t, h, "/ideas/i1/memos/m1/markdown")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", w.Code)
	}
	want := "# What does a house need?\n\n- Door\n- Window\n- Balcony\n\n<script>alert(1)</script>\n"
	if got := w.Body.String(); got != want {
		t.Errorf("body %q, want %q", got, want)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/markdown") {
		t.Errorf("Content-Type %q, want text/markdown", ct)
	}
	for _, path := range []string{"/ideas/i1/memos/nope/markdown", "/ideas/nope/memos/m1/markdown"} {
		if w := get(t, h, path); w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, w.Code)
		}
	}
}

func TestUnarchive(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	if w := post(t, h, "/ideas/i1/memos/m3/unarchive", nil); w.Code != http.StatusNoContent {
		t.Errorf("status %d, want 204", w.Code)
	}
	if w := post(t, h, "/ideas/i1/memos/nope/unarchive", nil); w.Code != http.StatusNotFound {
		t.Errorf("unknown memo: status %d, want 404", w.Code)
	}
	if want := []string{"i1/m3"}; !slices.Equal(b.unarchived, want) {
		t.Errorf("unarchived %q, want %q", b.unarchived, want)
	}
}

func TestLink(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	for _, tt := range []struct {
		path, to string
		code     int
	}{
		{"/ideas/i1/memos/m2/link", "m3", http.StatusNoContent},
		{"/ideas/i1/memos/m1/unlink", "m2", http.StatusNoContent},
		{"/ideas/i1/memos/m1/link", "nope", http.StatusNotFound},
		{"/ideas/i1/memos/m1/link", "", http.StatusBadRequest},
		{"/ideas/i1/memos/m1/link", "m1", http.StatusBadRequest},
	} {
		if w := post(t, h, tt.path, url.Values{"to": {tt.to}}); w.Code != tt.code {
			t.Errorf("%s to %q: status %d, want %d", tt.path, tt.to, w.Code, tt.code)
		}
	}
	if want := []string{"link i1/m2/m3", "unlink i1/m1/m2"}; !slices.Equal(b.links, want) {
		t.Errorf("links %q, want %q", b.links, want)
	}
}

// Archived memos and their links are not drawn, but the memos linked to an
// archived memo list it as a chip that unarchives it.
func TestArchivedMemoHidden(t *testing.T) {
	b := houseBackend()
	memos := b.memos["i1"]
	memos[0].Links[1].Archived = true // m1 → m3
	memos[2].Links[0].Archived = true // m3 → m1
	memos[2].ArchivedAt = time.Now()
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	for _, unwanted := range []string{`id="m3"`, `href="#m3"`, `data-to="m3"`, `data-from="m3"`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("page has %q", unwanted)
		}
	}
	for _, want := range []string{`id="m2"`, `href="#m2"`, `data-from="m1" data-to="m2"`, `data-unarchive="/ideas/i1/memos/m3/unarchive"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

// A change to an archived memo is refused with a reason the page can show.
func TestArchivedRefused(t *testing.T) {
	b := houseBackend()
	b.err = fmt.Errorf("memo m3: %w", store.ErrArchived)
	w := post(t, Handler(b), "/ideas/i1/inputs", url.Values{"memo": {"m3"}, "text": {"hi"}})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "archived") {
		t.Errorf("got %d: %s", w.Code, w.Body)
	}
}
