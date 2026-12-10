package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// fakeBackend is an in-memory Backend that records the calls it gets.
type fakeBackend struct {
	mu        sync.Mutex
	ideas     []store.Idea
	memos     map[string][]store.Memo
	layouts   map[string]store.Layout
	agents    map[string][]store.AgentRecord
	inputs    []string // "idea/memo/target/text"
	cancelled []string // "idea/agent"
	started   []string
	events    chan struct{}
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

func (f *fakeBackend) Memos(ideaID string) ([]store.Memo, error) { return f.memos[ideaID], nil }

func (f *fakeBackend) Layout(ideaID string) (store.Layout, error) { return f.layouts[ideaID], nil }

func (f *fakeBackend) Agents(ideaID string) ([]store.AgentRecord, error) {
	return f.agents[ideaID], nil
}

func (f *fakeBackend) StartIdea(text string) (store.Idea, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, text)
	return store.Idea{ID: "new1", Title: text}, nil
}

func (f *fakeBackend) Input(ideaID, memoID, target, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs = append(f.inputs, ideaID+"/"+memoID+"/"+target+"/"+text)
	return nil
}

func (f *fakeBackend) CancelAgent(ideaID, agentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = append(f.cancelled, ideaID+"/"+agentID)
	return nil
}

func (f *fakeBackend) Subscribe(ideaID string) (<-chan struct{}, func()) {
	return f.events, func() {}
}

func (f *fakeBackend) Limits() (int, int) { return 4, 250_000 }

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
				Links:   []string{"m2", "m3"},
				Inputs:  []store.Input{{ID: "n2", Target: "Balcony", Text: "research alternatives", Time: now.Add(-2 * time.Minute)}}},
			{ID: "m2", Title: "Balcony alternatives",
				Content: "Ways to get outdoor space:\n\n- **French balcony**\n- **Loggia**\n- **Roof terrace**",
				Links:   []string{"m1"}},
			{ID: "m3", Title: "Windows",
				Content: "| Frame | Cost |\n|---|---|\n| PVC | low |\n| Wood-alu | high |",
				Links:   []string{"m1"}},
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
		`href="#m2"`,  // link chip
		"working",     // badge on m2
		"Balcony:",    // input target
		"2 min ago",   // relative time
		"118k / 250k", // control agent context
		"/agents/a3/cancel",
		"<strong>balcony alternatives</strong>", // control result
		`<path d="M `,
		"/static/live.js",
		`style="--x: 440; --y: 520"`, // m3: its position plus the padding
		"--card-w: 320px; --card-h: 440px",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, "/agents/a2/cancel") {
		t.Error("finished agent has a cancel button")
	}
	if strings.Contains(body, "/agents/a4/cancel") {
		t.Error("idle agent has a cancel button")
	}
	if strings.Contains(body, "alert(1)") {
		t.Error("script in memo content was not stripped")
	}
}

func TestEmptyIdea(t *testing.T) {
	b := &fakeBackend{ideas: []store.Idea{{ID: "i1", Title: "Empty"}}}
	w := get(t, Handler(b), "/ideas/i1")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "No memos yet") {
		t.Fatalf("status %d, body lacks empty state:\n%s", w.Code, w.Body)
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
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ideas/new" {
		t.Errorf("no ideas: got %d to %q", w.Code, w.Header().Get("Location"))
	}
}

func TestNewIdea(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	if w := get(t, h, "/ideas/new"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `action="/ideas"`) {
		t.Fatalf("new page: status %d", w.Code)
	}
	w := post(t, h, "/ideas", url.Values{"text": {"Plan a garden"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ideas/new1" {
		t.Errorf("got %d to %q", w.Code, w.Header().Get("Location"))
	}
	if len(b.started) != 1 || b.started[0] != "Plan a garden" {
		t.Errorf("started %q", b.started)
	}
}

func TestInput(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	w := post(t, h, "/ideas/i1/inputs", url.Values{"memo": {"m1"}, "target": {"Balcony"}, "text": {"more"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ideas/i1#m1" {
		t.Errorf("got %d to %q", w.Code, w.Header().Get("Location"))
	}
	w = post(t, h, "/ideas/i1/inputs", url.Values{"text": {"idea-level"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ideas/i1" {
		t.Errorf("idea input: got %d to %q", w.Code, w.Header().Get("Location"))
	}
	want := []string{"i1/m1/Balcony/more", "i1///idea-level"}
	if fmt.Sprint(b.inputs) != fmt.Sprint(want) {
		t.Errorf("inputs %q, want %q", b.inputs, want)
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
