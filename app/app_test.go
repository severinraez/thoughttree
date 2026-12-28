package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/layout"
	"github.com/severinraez/thoughttree/store"
)

const timeout = 5 * time.Second

// turn is one call to a fake session, waiting for the test's reply.
type turn struct {
	ctx     context.Context
	cfg     agents.Config
	prompt  string
	session string
	isNew   bool
	reply   chan reply
}

type reply struct {
	answer string
	usage  agents.Usage
	err    error
}

// fakeStarter hands every turn to the test through a channel.
type fakeStarter struct {
	turns chan turn
	mu    sync.Mutex
	n     int

	missing []string // IDs of sessions that cannot be resumed
}

func newFakeStarter() *fakeStarter { return &fakeStarter{turns: make(chan turn)} }

func (f *fakeStarter) New(ctx context.Context, cfg agents.Config, prompt string) (Session, string, agents.Usage, error) {
	f.mu.Lock()
	f.n++
	s := &fakeSession{f: f, cfg: cfg, id: fmt.Sprintf("session-%d", f.n)}
	f.mu.Unlock()
	answer, u, err := s.run(ctx, prompt, true)
	return s, answer, u, err
}

func (f *fakeStarter) Resume(cfg agents.Config, id string) Session {
	return &fakeSession{f: f, cfg: cfg, id: id}
}

func (f *fakeStarter) Exists(cfg agents.Config, id string) bool {
	return !slices.Contains(f.missing, id)
}

type fakeSession struct {
	f   *fakeStarter
	cfg agents.Config
	id  string
}

func (s *fakeSession) ID() string { return s.id }

func (s *fakeSession) Send(ctx context.Context, prompt string) (string, agents.Usage, error) {
	return s.run(ctx, prompt, false)
}

func (s *fakeSession) run(ctx context.Context, prompt string, isNew bool) (string, agents.Usage, error) {
	t := turn{ctx: ctx, cfg: s.cfg, prompt: prompt, session: s.id, isNew: isNew, reply: make(chan reply, 1)}
	select {
	case s.f.turns <- t:
	case <-ctx.Done():
		return "", agents.Usage{}, ctx.Err()
	}
	select {
	case r := <-t.reply:
		return r.answer, r.usage, r.err
	case <-ctx.Done():
		return "", agents.Usage{}, fmt.Errorf("interrupted: %w", ctx.Err())
	}
}

func (f *fakeStarter) next(t *testing.T) turn {
	t.Helper()
	select {
	case tr := <-f.turns:
		return tr
	case <-time.After(timeout):
		t.Fatal("timed out waiting for a turn")
		return turn{}
	}
}

func (tr turn) answer(text string) { tr.reply <- reply{answer: text, usage: usage(10)} }

func usage(context int) agents.Usage {
	return agents.Usage{InputTokens: context, OutputTokens: 5}
}

// caller returns the identity behind the turn's MCP token.
func (tr turn) caller(t *testing.T, a *App) Caller {
	t.Helper()
	var cfg struct {
		MCPServers map[string]struct {
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(tr.cfg.MCPConfig), &cfg); err != nil {
		t.Fatalf("mcp config: %v", err)
	}
	token, ok := strings.CutPrefix(cfg.MCPServers["thoughttree"].Headers["Authorization"], "Bearer ")
	if !ok {
		t.Fatalf("no bearer token in %s", tr.cfg.MCPConfig)
	}
	c, ok := a.Authenticate(token)
	if !ok {
		t.Fatalf("unknown token %q", token)
	}
	return c
}

func newApp(t *testing.T, opts Options) (*App, *fakeStarter) {
	t.Helper()
	if opts.Store == nil {
		st, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		opts.Store = st
	}
	f := newFakeStarter()
	opts.Starter = f
	if opts.MCPURL == "" {
		opts.MCPURL = "http://localhost:8080/mcp"
	}
	a, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a, f
}

// waitFor polls cond until it holds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func agentStatus(t *testing.T, a *App, ideaID, agentID string) store.AgentRecord {
	t.Helper()
	rec, err := a.st.Agent(ideaID, agentID)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func waitStatus(t *testing.T, a *App, ideaID, agentID, status string) store.AgentRecord {
	t.Helper()
	var rec store.AgentRecord
	waitFor(t, "agent "+agentID+" "+status, func() bool {
		rec = agentStatus(t, a, ideaID, agentID)
		return rec.Status == status
	})
	return rec
}

func TestStartIdeaSendsInputToControlAgent(t *testing.T) {
	a, f := newApp(t, Options{WorkDir: "/work", Launcher: []string{"/bin/nagent", "/work"}})
	idea, err := a.StartIdea("What does a house need?", nil)
	if err != nil {
		t.Fatal(err)
	}
	if idea.Title != "What does a house need?" || len(idea.Inputs) != 1 {
		t.Errorf("idea = %+v", idea)
	}
	tr := f.next(t)
	if !tr.isNew || !strings.Contains(tr.prompt, "What does a house need?") {
		t.Errorf("first turn: new=%v prompt=%q", tr.isNew, tr.prompt)
	}
	if len(tr.cfg.Tools) != 0 || len(tr.cfg.Command) != 0 {
		t.Errorf("control agent has tools %v, command %v", tr.cfg.Tools, tr.cfg.Command)
	}
	if !slices.Equal(tr.cfg.AllowedTools, []string{"mcp__thoughttree__*"}) || tr.cfg.AppendSystemPrompt != ControlSystemPrompt {
		t.Errorf("control config = %+v", tr.cfg)
	}
	c := tr.caller(t, a)
	if c.Role != store.RoleControl || c.IdeaID != idea.ID {
		t.Errorf("caller = %+v", c)
	}
	if rec := agentStatus(t, a, idea.ID, c.AgentID); rec.Status != store.StatusRunning {
		t.Errorf("status during turn = %s", rec.Status)
	}
	tr.answer("Delegated.")
	rec := waitStatus(t, a, idea.ID, c.AgentID, store.StatusIdle)
	if rec.Result != "Delegated." || rec.SessionID != tr.session || rec.Context != 10 || rec.Tokens != 15 {
		t.Errorf("record = %+v", rec)
	}

	// Input on a memo reaches the same session.
	m, err := a.CreateMemo(c, "List", "- balcony", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Input(idea.ID, m.ID, "balcony", "research alternatives", nil); err != nil {
		t.Fatal(err)
	}
	tr = f.next(t)
	want := fmt.Sprintf("[input ID on memo %s \"List\", about \"balcony\"]\nresearch alternatives", m.ID)
	if tr.isNew || tr.session != rec.SessionID || anonInputs(tr.prompt) != want {
		t.Errorf("second turn: new=%v session=%s prompt=%q", tr.isNew, tr.session, tr.prompt)
	}
	tr.answer("ok")
}

func TestSpawnResultReachesControlAgent(t *testing.T) {
	a, f := newApp(t, Options{WorkDir: "/work", Launcher: []string{"/bin/nagent", "/work"}})
	idea, err := a.StartIdea("What does a house need?", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	id, err := a.SpawnAgent(c, Spawn{Task: "parts", Note: "List the parts of a house.", Tools: []string{"WebSearch"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SpawnAgent(c, Spawn{Task: "x", Note: "y", Tools: []string{"Agent"}}); err == nil {
		t.Error("spawn with tool Agent succeeded")
	}
	ctl.answer("Spawned.")

	sub := f.next(t)
	sc := sub.caller(t, a)
	if sc.AgentID != id || sc.Role != store.RoleSubagent {
		t.Errorf("subagent caller = %+v", sc)
	}
	if sub.prompt != "List the parts of a house." {
		t.Errorf("subagent prompt = %q", sub.prompt)
	}
	wantAllowed := []string{"WebSearch", "Agent", "Skill", "mcp__thoughttree__get_idea", "mcp__thoughttree__get_memo", "mcp__thoughttree__search_memos", "mcp__thoughttree__get_image", "mcp__thoughttree__create_memo", "mcp__thoughttree__update_memo", "mcp__thoughttree__edit_memo", "mcp__thoughttree__add_image", "mcp__thoughttree__add_file", "mcp__thoughttree__get_file", "mcp__thoughttree__link_memos", "mcp__thoughttree__list_helper_changes"}
	if !slices.Equal(sub.cfg.Tools, []string{"WebSearch", "Agent", "Skill"}) || !slices.Equal(sub.cfg.AllowedTools, wantAllowed) ||
		sub.cfg.Dir != "/work" || !slices.Equal(sub.cfg.Command, []string{"/bin/nagent", "/work"}) {
		t.Errorf("subagent config = %+v", sub.cfg)
	}
	if sub.cfg.AutoCompact != 400_000 || ctl.cfg.AutoCompact != 0 {
		t.Errorf("auto-compact: subagent %d, control agent %d", sub.cfg.AutoCompact, ctl.cfg.AutoCompact)
	}
	if _, err := a.CreateMemo(sc, "x", "y", nil, MemoReport{Minor: true}); err == nil {
		t.Error("subagent CreateMemo without a report succeeded")
	}
	if _, _, err := a.ArchiveMemos(sc, []string{"00000000"}); !errors.Is(err, ErrNotControl) {
		t.Errorf("subagent ArchiveMemos: %v", err)
	}
	sub.answer("door, window, balcony")

	ctl = f.next(t)
	if ctl.session != "session-1" || !strings.HasPrefix(ctl.prompt, `[result from agent `+id+`, task "parts"]`+"\nMemos changed: none\n\n") ||
		!strings.Contains(ctl.prompt, "door, window, balcony") {
		t.Errorf("control turn: session=%s prompt=%q", ctl.session, ctl.prompt)
	}
	rec := waitStatus(t, a, idea.ID, id, store.StatusFinished)
	if rec.Result != "door, window, balcony" {
		t.Errorf("subagent record = %+v", rec)
	}

	// send_to_agent continues the subagent's session.
	if err := a.SendToAgent(c, id, nil, "And a cellar?", false); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub2 := f.next(t)
	if sub2.isNew || sub2.session != sub.session || sub2.prompt != "And a cellar?" {
		t.Errorf("send_to_agent turn: %+v", sub2)
	}
	sub2.reply <- reply{err: errors.New("boom")}
	ctl = f.next(t)
	if !strings.HasPrefix(ctl.prompt, "[agent "+id+" failed") || !strings.Contains(ctl.prompt, "boom") {
		t.Errorf("failure message = %q", ctl.prompt)
	}
	rec = agentStatus(t, a, idea.ID, id)
	if rec.Status != store.StatusFailed || !strings.Contains(rec.Error, "boom") {
		t.Errorf("failed record = %+v", rec)
	}
	ctl.answer("ok")
}

func TestSpawnLimit(t *testing.T) {
	a, f := newApp(t, Options{MaxSubagents: 1})
	if _, err := a.StartIdea("idea", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	first, err := a.SpawnAgent(c, Spawn{Task: "a", Note: "a"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.SpawnAgent(c, Spawn{Task: "b", Note: "b"})
	if err == nil || !strings.Contains(err.Error(), "limit reached") || !strings.Contains(err.Error(), first) {
		t.Fatalf("second spawn: %v", err)
	}
	ctl.answer("ok")
	sub := f.next(t)
	sub.answer("done")
	f.next(t).answer("ok") // the result reaches the control agent
	waitFor(t, "limit to free", func() bool {
		_, err := a.SpawnAgent(c, Spawn{Task: "b", Note: "b"})
		return err == nil
	})
	f.next(t).answer("done")
	f.next(t).answer("ok")
}

func TestCancelAgent(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	id, err := a.SpawnAgent(c, Spawn{Task: "slow", Note: "work"})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub := f.next(t)
	if err := a.CancelAgent(idea.ID, id); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sub.ctx.Done():
	case <-time.After(timeout):
		t.Fatal("turn was not interrupted")
	}
	ctl = f.next(t)
	if !strings.HasPrefix(ctl.prompt, "[agent "+id+" was cancelled by the user") {
		t.Errorf("control told %q", ctl.prompt)
	}
	ctl.answer("ok")
	waitFor(t, "subagent to stop", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return !a.agents[key(idea.ID, id)].active
	})
	if rec := agentStatus(t, a, idea.ID, id); rec.Status != store.StatusCancelled {
		t.Errorf("status = %s", rec.Status)
	}
	if _, err := a.CancelSubagent(c, id); err == nil {
		t.Error("cancelling a stopped agent succeeded")
	}
}

// An agent with a queued message can be cancelled, so it must count as
// running before its mailbox has picked the message up.
func TestQueuedAgentIsCancellable(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	defer ctl.answer("ok")

	a.mu.Lock() // keeps the mailbox from picking up the message
	defer a.mu.Unlock()
	ag, err := a.newAgentLocked(store.AgentRecord{IdeaID: idea.ID, Role: store.RoleSubagent, Task: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if a.cancelLocked(ag) {
		t.Error("cancelled an idle agent")
	}
	a.enqueueLocked(ag, store.Message{Text: "work"})
	if rec := agentStatus(t, a, idea.ID, ag.rec.ID); rec.Status != store.StatusRunning {
		t.Errorf("status with a queued message = %s; want running", rec.Status)
	}
	if !a.cancelLocked(ag) {
		t.Error("could not cancel an agent with a queued message")
	}
}

func TestRotation(t *testing.T) {
	a, f := newApp(t, Options{RotateAt: 100})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	old := ctl.caller(t, a)
	ctl.reply <- reply{answer: "ok", usage: usage(150)}

	ctl = f.next(t)
	if !strings.HasPrefix(ctl.prompt, "[hand over]") {
		t.Fatalf("expected finish work, got %q", ctl.prompt)
	}
	// Input arriving meanwhile goes to the successor.
	if err := a.Input(idea.ID, "", "", "more please", nil); err != nil {
		t.Fatal(err)
	}
	if err := a.FinishWork(old, "Agent a1 researches balconies."); err != nil {
		t.Fatal(err)
	}
	ctl.answer("Done.")

	next := f.next(t)
	if !next.isNew || next.session == ctl.session {
		t.Errorf("successor did not start a new session: %+v", next)
	}
	if !strings.Contains(next.prompt, "Agent a1 researches balconies.") || !strings.Contains(next.prompt, "list_agents") ||
		!strings.HasSuffix(anonInputs(next.prompt), "[input ID on the idea]\nmore please") {
		t.Errorf("continue prompt = %q", next.prompt)
	}
	nc := next.caller(t, a)
	if nc.AgentID == old.AgentID || nc.Role != store.RoleControl {
		t.Errorf("successor = %+v", nc)
	}
	next.answer("ok")
	rec := waitStatus(t, a, idea.ID, old.AgentID, store.StatusFinished)
	if rec.Result != "Agent a1 researches balconies." {
		t.Errorf("old record = %+v", rec)
	}
	if err := a.FinishWork(old, "again"); err == nil {
		t.Error("second finish_work succeeded")
	}
}

func TestEventsPublished(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	events, cancel := a.Subscribe(idea.ID)
	defer cancel()
	ctl.answer("ok")
	select {
	case <-events:
	case <-time.After(timeout):
		t.Fatal("no event")
	}
	// Drain, then a memo change publishes again.
	waitStatus(t, a, idea.ID, ctl.caller(t, a).AgentID, store.StatusIdle)
	select {
	case <-events:
	default:
	}
	if _, err := a.CreateMemo(ctl.caller(t, a), "m", "c", nil, MemoReport{Minor: true}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-events:
	case <-time.After(timeout):
		t.Fatal("no event for the memo")
	}
}

func TestMemoLayout(t *testing.T) {
	a, f := newApp(t, Options{})
	if _, err := a.StartIdea("idea", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	defer ctl.answer("ok")
	c := ctl.caller(t, a)
	a.dropPlaceholders(c.IdeaID, func(string) bool { return true }) // of the first input
	create := func(title string, links ...string) store.Memo {
		t.Helper()
		m, err := a.CreateMemo(c, title, "", links, MemoReport{Minor: true})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	root := create("root")
	a1 := create("a1", root.ID)
	a2 := create("a2", root.ID)
	b := create("b", a1.ID)
	other := create("other")
	l, err := a.Layout(c.IdeaID)
	if err != nil {
		t.Fatal(err)
	}
	want := store.Layout{root.ID: {X: 0, Y: 0}, a1.ID: {X: 400, Y: 0}, a2.ID: {X: 0, Y: 480}, b.ID: {X: 800, Y: 0}, other.ID: {X: 1200, Y: 0}}
	if !maps.Equal(l, want) {
		t.Errorf("layout = %v; want %v", l, want)
	}
	// An archived memo takes up no room.
	if _, err := a.st.ArchiveMemo(c.IdeaID, other.ID, store.ArchivedByUser); err != nil {
		t.Fatal(err)
	}
	next := create("next")
	if l, err := a.Layout(c.IdeaID); err != nil || l[next.ID] != (store.Frame{X: 1200, Y: 0}) {
		t.Errorf("after archiving: layout = %v, %v; want %s at 1200,0", l, err, next.ID)
	}
	if !slices.Contains(a1.LinkIDs(false), root.ID) {
		t.Errorf("a1 links = %v", a1.Links)
	}
	if _, err := a.CreateMemo(c, "bad", "", []string{"nope0000"}, MemoReport{Minor: true}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("link to missing memo: %v", err)
	}
}

func TestMoveResizeAndResetLayout(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := st.CreateIdea("idea")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, title := range []string{"root", "child"} {
		m, err := st.CreateMemo(idea.ID, store.Memo{Title: title})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	if err := st.LinkMemos(idea.ID, ids[0], ids[1]); err != nil {
		t.Fatal(err)
	}
	a, _ := newApp(t, Options{Store: st})
	events, cancel := a.Subscribe(idea.ID)
	defer cancel()
	check := func(what string, want store.Layout) {
		t.Helper()
		if l, err := a.Layout(idea.ID); err != nil || !maps.Equal(l, want) {
			t.Errorf("%s: layout = %v, %v; want %v", what, l, err, want)
		}
		select {
		case <-events:
		default:
			t.Errorf("%s: no event", what)
		}
	}

	if err := a.MoveMemo(idea.ID, ids[0], store.Position{X: 700, Y: 300}); err != nil {
		t.Fatal(err)
	}
	check("move", store.Layout{ids[0]: {X: 700, Y: 300}, ids[1]: {X: 400, Y: 0}})
	if err := a.MoveMemo(idea.ID, ids[1], store.Position{X: -20, Y: -50}); err != nil {
		t.Fatal(err)
	}
	check("move left and up", store.Layout{ids[0]: {X: 700, Y: 300}, ids[1]: {X: -20, Y: -50}})
	if err := a.ResizeMemo(idea.ID, ids[0], store.Size{W: 500, H: 900}); err != nil {
		t.Fatal(err)
	}
	check("resize", store.Layout{ids[0]: {X: 700, Y: 300, W: 500, H: 900}, ids[1]: {X: -20, Y: -50}})
	if err := a.ResizeMemo(idea.ID, ids[1], store.Size{W: -1, H: 1}); err != nil {
		t.Fatal(err)
	}
	check("resize below the least size", store.Layout{
		ids[0]: {X: 700, Y: 300, W: 500, H: 900}, ids[1]: {X: -20, Y: -50, W: layout.MinWidth, H: layout.MinHeight}})
	if err := a.MoveMemo(idea.ID, ids[0], store.Position{X: 10, Y: 20}); err != nil {
		t.Fatal(err)
	}
	check("move a resized memo", store.Layout{
		ids[0]: {X: 10, Y: 20, W: 500, H: 900}, ids[1]: {X: -20, Y: -50, W: layout.MinWidth, H: layout.MinHeight}})
	if _, err := a.ResetLayout(idea.ID, false, 0, nil); err != nil {
		t.Fatal(err)
	}
	check("reset", store.Layout{ids[0]: {X: 400, Y: 0}, ids[1]: {X: 0, Y: 0}})
	archived, err := st.CreateMemo(idea.ID, store.Memo{Title: "archived"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ArchiveMemo(idea.ID, archived.ID, store.ArchivedByUser); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ResetLayout(idea.ID, false, 0, nil); err != nil {
		t.Fatal(err)
	}
	check("reset leaves out archived memos", store.Layout{ids[0]: {X: 400, Y: 0}, ids[1]: {X: 0, Y: 0}})

	if err := a.BookmarkMemo(idea.ID, ids[0], true); err != nil {
		t.Fatal(err)
	}
	check("a bookmark moves nothing yet", store.Layout{ids[0]: {X: 400, Y: 0}, ids[1]: {X: 0, Y: 0}})
	if _, err := a.ResetLayout(idea.ID, false, 0, nil); err != nil {
		t.Fatal(err)
	}
	check("reset with a bookmark", store.Layout{ids[0]: {X: 0, Y: 0}, ids[1]: {X: 400, Y: 0}})

	if err := a.MoveMemo(idea.ID, "nope0000", store.Position{}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("move a missing memo: %v", err)
	}
	if err := a.ResizeMemo(idea.ID, "nope0000", store.Size{}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("resize a missing memo: %v", err)
	}
	if _, err := a.ResetLayout("nope0000", false, 0, nil); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("reset a missing idea: %v", err)
	}
}

// SetLayout goes back to what ResetLayout returned, also if memos were created
// or archived in between.
func TestUndoResetLayout(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := st.CreateIdea("idea")
	if err != nil {
		t.Fatal(err)
	}
	create := func(title string) string {
		t.Helper()
		m, err := st.CreateMemo(idea.ID, store.Memo{Title: title})
		if err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	kept, gone := create("kept"), create("gone")
	a, _ := newApp(t, Options{Store: st})
	own := store.Layout{kept: {X: 700, Y: 300, W: 500, H: 900}, gone: {X: 50, Y: 60}}
	if err := st.SetLayout(idea.ID, own); err != nil {
		t.Fatal(err)
	}

	before, err := a.ResetLayout(idea.ID, false, 0, nil)
	if err != nil || !maps.Equal(before, own) {
		t.Fatalf("reset returned %v, %v; want %v", before, err, own)
	}
	if again, err := a.ResetLayout(idea.ID, false, 0, nil); err != nil || again != nil {
		t.Errorf("reset that changes nothing returned %v, %v; want nil", again, err)
	}
	if err := a.SetLayout(idea.ID, before); err != nil {
		t.Fatal(err)
	}
	if l, err := a.Layout(idea.ID); err != nil || !maps.Equal(l, own) {
		t.Errorf("undone: layout = %v, %v; want %v", l, err, own)
	}

	if _, err := a.ResetLayout(idea.ID, false, 0, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.ArchiveMemo(idea.ID, gone); err != nil {
		t.Fatal(err)
	}
	added := create("added")
	before["nope0000"] = store.Frame{X: 1}
	if err := a.SetLayout(idea.ID, before); err != nil {
		t.Fatal(err)
	}
	l, err := a.Layout(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := l[added]; !ok || len(l) != 2 || l[kept] != own[kept] {
		t.Errorf("undone after changes: layout = %v; want %s as before and %s placed", l, kept, added)
	}

	if err := a.SetLayout(idea.ID, store.Layout{kept: {X: -5, Y: -5, W: 1, H: 1}, added: {X: 900}}); err != nil {
		t.Fatal(err)
	}
	if l, err := a.Layout(idea.ID); err != nil || l[kept] != (store.Frame{X: -5, Y: -5, W: layout.MinWidth, H: layout.MinHeight}) {
		t.Errorf("out of bounds: layout = %v, %v", l, err)
	}
	if err := a.SetLayout("nope0000", nil); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("missing idea: %v", err)
	}
}

// Memos without a stored position, such as those of older versions, are
// placed when the app starts; the others stay where they are.
func TestStartPlacesUnplacedMemos(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := st.CreateIdea("idea")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, title := range []string{"root", "child", "moved"} {
		m, err := st.CreateMemo(idea.ID, store.Memo{Title: title})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	if err := st.LinkMemos(idea.ID, ids[0], ids[1]); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPosition(idea.ID, ids[2], store.Position{X: 7, Y: 900}); err != nil {
		t.Fatal(err)
	}

	a, _ := newApp(t, Options{Store: st})
	l, err := a.Layout(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := store.Layout{ids[0]: {X: 0, Y: 0}, ids[1]: {X: 400, Y: 0}, ids[2]: {X: 7, Y: 900}} // child: beside root
	if !maps.Equal(l, want) {
		t.Errorf("layout = %v; want %v", l, want)
	}
}

func TestRestartResumesControlAgent(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := st.CreateIdea("idea")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := st.SaveAgent(store.AgentRecord{IdeaID: idea.ID, Role: store.RoleControl, Task: "control", Status: store.StatusRunning, SessionID: "old-session"})
	if err != nil {
		t.Fatal(err)
	}
	a, f := newApp(t, Options{Store: st})
	if got := agentStatus(t, a, idea.ID, rec.ID); got.Status != store.StatusSuspended {
		t.Errorf("status after restart = %s", got.Status)
	}
	if err := a.Input(idea.ID, "", "", "hello", nil); err != nil {
		t.Fatal(err)
	}
	tr := f.next(t)
	if tr.isNew || tr.session != "old-session" {
		t.Errorf("turn after restart: %+v", tr)
	}
	tr.answer("ok")
}

// spawnAndClose runs a subagent with the given tools to its result in an app
// on st and closes the app. It returns the IDs of the idea and the subagent.
func spawnAndClose(t *testing.T, st *store.Store, tools []string) (ideaID, agentID string) {
	t.Helper()
	a, f := newApp(t, Options{Store: st})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	agentID, err = a.SpawnAgent(ctl.caller(t, a), Spawn{Task: "t", Note: "p", Tools: tools})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	f.next(t).answer("done")
	f.next(t).answer("ok") // the result reaches the control agent
	a.Close()
	return idea.ID, agentID
}

// restartedControl opens an app on st and returns its control agent's turn on
// a new input.
func restartedControl(t *testing.T, st *store.Store, ideaID string) (*App, *fakeStarter, turn) {
	t.Helper()
	a, f := newApp(t, Options{Store: st})
	if err := a.Input(ideaID, "", "", "more", nil); err != nil {
		t.Fatal(err)
	}
	return a, f, f.next(t)
}

func TestSubagentReadDirs(t *testing.T) {
	a, f := newApp(t, Options{WorkDir: "/work", Launcher: []string{"/bin/nagent", "/work"}, ReadDirs: []string{"/lib/a", "/lib/b"}})
	if _, err := a.StartIdea("Use the libraries.", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	if _, err := a.SpawnAgent(ctl.caller(t, a), Spawn{Task: "t", Note: "n", Tools: []string{"Read"}}); err != nil {
		t.Fatal(err)
	}
	if len(ctl.cfg.AddDirs) != 0 || len(ctl.cfg.Env) != 0 || ctl.cfg.AppendSystemPrompt != ControlSystemPrompt {
		t.Errorf("control agent config = %+v", ctl.cfg)
	}
	ctl.answer("Spawned.")
	sub := f.next(t)
	if !slices.Equal(sub.cfg.AddDirs, []string{"/lib/a", "/lib/b"}) || !slices.Equal(sub.cfg.Env, []string{"NONO_READ_DIRS=/lib/a:/lib/b"}) {
		t.Errorf("subagent add dirs %v, env %v", sub.cfg.AddDirs, sub.cfg.Env)
	}
	if !strings.HasPrefix(sub.cfg.AppendSystemPrompt, SubagentSystemPrompt) || !strings.Contains(sub.cfg.AppendSystemPrompt, "read these directories, but not write them: /lib/a, /lib/b.") {
		t.Errorf("subagent prompt ends %q", sub.cfg.AppendSystemPrompt[len(SubagentSystemPrompt):])
	}
	sub.answer("done")
}

func TestRestartKeepsSubagentTools(t *testing.T) {
	for _, tools := range [][]string{{"Read", "Bash"}, nil} {
		t.Run(fmt.Sprint(tools), func(t *testing.T) {
			st, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			ideaID, id := spawnAndClose(t, st, tools)
			a, f, ctl := restartedControl(t, st, ideaID)
			if err := a.SendToAgent(ctl.caller(t, a), id, nil, "go on", false); err != nil {
				t.Fatal(err)
			}
			ctl.answer("ok")
			sub := f.next(t)
			if sub.isNew || sub.prompt != "go on" {
				t.Errorf("subagent turn: new=%v prompt=%q", sub.isNew, sub.prompt)
			}
			tools := append(slices.Clone(tools), "Agent", "Skill")
			if !slices.Equal(sub.cfg.Tools, tools) || !slices.Equal(sub.cfg.AllowedTools, append(slices.Clone(tools), subagentMCPTools...)) {
				t.Errorf("after restart: tools %v, allowed %v; want tools %v", sub.cfg.Tools, sub.cfg.AllowedTools, tools)
			}
		})
	}
}

// A record changed on disk grants no tools that spawning would refuse, and a
// control agent none at all.
func TestRestartDropsForbiddenTools(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ideaID, id := spawnAndClose(t, st, []string{"Read"})
	recs, err := st.Agents(ideaID)
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range recs {
		rec.Tools = []string{"Agent", "Read", "default", "Read,Agent"}
		if _, err := st.SaveAgent(rec); err != nil {
			t.Fatal(err)
		}
	}
	a, f, ctl := restartedControl(t, st, ideaID)
	if len(ctl.cfg.Tools) != 0 || !slices.Equal(ctl.cfg.AllowedTools, []string{controlAllowed}) {
		t.Errorf("control agent: tools %v, allowed %v", ctl.cfg.Tools, ctl.cfg.AllowedTools)
	}
	if err := a.SendToAgent(ctl.caller(t, a), id, nil, "go on", false); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub := f.next(t)
	// Agent comes from the runner, not from the record.
	want := []string{"Read", "Agent", "Skill"}
	if !slices.Equal(sub.cfg.Tools, want) || !slices.Equal(sub.cfg.AllowedTools, append(want, subagentMCPTools...)) {
		t.Errorf("subagent: tools %v, allowed %v; want only Read and those of the runner", sub.cfg.Tools, sub.cfg.AllowedTools)
	}
}

// Subagents from before tools were stored are listed but not continued.
func TestRestartWithUnknownTools(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ideaID, id := spawnAndClose(t, st, []string{"Read"})
	rec, err := st.Agent(ideaID, id)
	if err != nil {
		t.Fatal(err)
	}
	rec.Tools = nil
	if _, err := st.SaveAgent(rec); err != nil {
		t.Fatal(err)
	}
	a, _, ctl := restartedControl(t, st, ideaID)
	c := ctl.caller(t, a)
	err = a.SendToAgent(c, id, nil, "go on", false)
	if err == nil || !strings.Contains(err.Error(), "spawn_agent") {
		t.Errorf("SendToAgent = %v; want an error that points to spawn_agent", err)
	}
	if recs, err := a.ListAgents(c); err != nil || len(recs) != 2 {
		t.Errorf("ListAgents = %+v, %v; want both agents", recs, err)
	}
	if rec := agentStatus(t, a, ideaID, id); rec.Status != store.StatusFinished || rec.Result != "done" {
		t.Errorf("record after refusal = %+v", rec)
	}
	ctl.answer("ok")
}

// While a turn runs, the context size follows the session's events. It is
// not saved then: that would change Updated, and with it the agents' order.
func TestLiveContext(t *testing.T) {
	a, f := newApp(t, Options{RotateAt: 100_000})
	idea, err := a.StartIdea("hello", nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := f.next(t)
	record := func() store.AgentRecord {
		t.Helper()
		recs, err := a.Agents(idea.ID)
		if err != nil || len(recs) != 1 {
			t.Fatalf("agents = %+v, %v", recs, err)
		}
		return recs[0]
	}
	before := record()
	changed, cancel := a.Subscribe(idea.ID)
	defer cancel()

	tr.cfg.OnEvent(agents.Event{Kind: agents.EventContext, Context: 1234})
	select {
	case <-changed:
	case <-time.After(timeout):
		t.Fatal("no change published")
	}
	if rec := record(); rec.Context != 1234 || !rec.Updated.Equal(before.Updated) {
		t.Errorf("context %d, updated %v; want 1234, %v", rec.Context, rec.Updated, before.Updated)
	}
	if es, _, _, err := a.Transcript(idea.ID, before.ID, 0); err != nil || len(es) != 1 {
		t.Errorf("transcript = %s, %v; want only the prompt", show(es), err)
	}
	// The same size again is no change.
	tr.cfg.OnEvent(agents.Event{Kind: agents.EventContext, Context: 1234})
	select {
	case <-changed:
		t.Error("change published for the same context size")
	default:
	}

	// An interrupted turn reports no usage; the last known size stays.
	if err := a.CancelAgent(idea.ID, before.ID); err != nil {
		t.Fatal(err)
	}
	a.Close()
	recs, err := a.st.Agents(idea.ID)
	if err != nil || len(recs) != 1 || recs[0].Context != 1234 {
		t.Errorf("stored agents = %+v, %v", recs, err)
	}
}

func TestContextBudget(t *testing.T) {
	a, _ := newApp(t, Options{RotateAt: 100_000})
	if c, s := a.ContextBudget(store.RoleControl), a.ContextBudget(store.RoleSubagent); c != 100_000 || s != SubagentCompactAt {
		t.Errorf("budgets: control %d, subagent %d", c, s)
	}
}

// New memos go by what the browser told at the last reset: the height of the
// cards, unless a memo's content changed since, and the columns.
func TestPlaceAfterReset(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	defer ctl.answer("ok")
	c := ctl.caller(t, a)
	a.dropPlaceholders(c.IdeaID, func(string) bool { return true }) // of the first input
	create := func(title string, links ...string) store.Memo {
		t.Helper()
		m, err := a.CreateMemo(c, title, "", links, MemoReport{Minor: true})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	root, other := create("root"), create("other")
	heights := map[string]int{root.ID: 200, other.ID: 200}
	if _, err := a.ResetLayout(idea.ID, false, 1, heights); err != nil {
		t.Fatal(err)
	}
	child := create("child", root.ID)
	l, _ := a.Layout(idea.ID)
	// The other memo was updated last, so it is above.
	want := store.Layout{other.ID: {}, root.ID: {Y: 240}, child.ID: {Y: 480}}
	if !maps.Equal(l, want) {
		t.Errorf("layout = %v; want %v", l, want)
	}
	content := "longer"
	m, _ := a.st.Memo(idea.ID, other.ID)
	if _, err := a.UpdateMemo(c, other.ID, m.Version, nil, &content, MemoReport{Minor: true}); err != nil {
		t.Fatal(err)
	}
	below := create("below", other.ID)
	l, _ = a.Layout(idea.ID)
	want = store.Layout{other.ID: {}, below.ID: {Y: 480}, root.ID: {Y: 960}, child.ID: {Y: 1200}}
	if !maps.Equal(l, want) {
		t.Errorf("after an update: layout = %v; want %v", l, want)
	}
}
