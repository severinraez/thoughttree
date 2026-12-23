package mcpserver

import (
	"context"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/store"
)

// cliKey makes a key and returns it, taken from the command.
func cliKey(t *testing.T, a *app.App, ideaID string) string {
	t.Helper()
	cmd, err := a.AddCLIKey(ideaID, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(cmd, "Bearer ")
	if !ok || !strings.HasPrefix(cmd, "claude mcp add --transport http --scope local thoughttree-cli ") || !strings.Contains(cmd, "http://test/mcp") {
		t.Fatalf("command = %q", cmd)
	}
	return strings.TrimSuffix(rest, `"`)
}

// pipeListener is a listener within the process, as tests may run where they
// cannot listen on a port.
type pipeListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.UnixAddr{Name: "pipe"} }

func (l *pipeListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

// serve serves h until the test ends, over real connections: the server has
// to ask a CLI session for its directory, on a stream of its own.
func serve(t *testing.T, h http.Handler) *pipeListener {
	l := &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
	srv := &http.Server{Handler: h}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return l
}

type bearer struct {
	key string
	rt  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return b.rt.RoundTrip(r)
}

func connectCLI(t *testing.T, l *pipeListener, key, dir string) (*mcp.ClientSession, error) {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "claude-code", Version: "9.9"}, nil)
	if dir != "" {
		client.AddRoots(&mcp.Root{URI: "file://" + dir})
	}
	rt := &http.Transport{DialContext: l.dial}
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: "http://test/mcp", HTTPClient: &http.Client{Transport: bearer{key, rt}}, MaxRetries: -1}, nil)
	if err == nil {
		t.Cleanup(func() { cs.Close() })
	}
	return cs, err
}

func waitCLI(t *testing.T, a *app.App, ideaID, what string, ok func([]store.CLISession) bool) []store.CLISession {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		cs, err := a.CLISessions(ideaID)
		if err != nil {
			t.Fatal(err)
		}
		if ok(cs) {
			return cs
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: got %+v", what, cs)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestCLISession(t *testing.T) {
	a, _, h, idea := setup(t)
	l := serve(t, h)
	key := cliKey(t, a, idea.ID)
	one, err := connectCLI(t, l, key, "/home/me/my%20app")
	if err != nil {
		t.Fatal(err)
	}
	two, err := connectCLI(t, l, key, "/home/me/my%20app")
	if err != nil {
		t.Fatal(err)
	}
	cs := waitCLI(t, a, idea.ID, "both sessions with their directory", func(cs []store.CLISession) bool {
		return len(cs) == 2 && cs[0].Dir != "" && cs[1].Dir != ""
	})
	if c := cs[0]; c.Dir != "/home/me/my app" || c.DisplayName() != "laptop" || c.Client != "claude-code 9.9" || !c.Connected() {
		t.Errorf("session = %+v", c)
	}
	if got, _ := a.Idea(idea.ID); len(got.CLIKeys) != 1 || got.CLIKeys[0].Dir != "/home/me/my app" || strings.Contains(key, got.CLIKeys[0].Hash) {
		t.Errorf("keys = %+v", got.CLIKeys)
	}
	if got, want := toolNames(t, one), []string{"add_file", "add_image", "create_memo", "edit_memo", "get_file", "get_idea", "get_image", "get_memo", "search_memos", "update_memo"}; !slices.Equal(got, want) {
		t.Errorf("tools = %v, want %v", got, want)
	}

	// Each session is the author of its own changes and reads.
	var made struct {
		MemoID  string `json:"memo_id"`
		Version int    `json:"version"`
	}
	if res := call(t, one, "create_memo", map[string]any{"title": "Doors", "content": "oak", "changes": []map[string]string{{"note": "A list"}}}, &made); res.IsError {
		t.Fatal(text(res))
	}
	call(t, two, "get_memo", map[string]any{"memo_id": made.MemoID}, nil)
	if res := call(t, two, "edit_memo", map[string]any{"memo_id": made.MemoID, "edits": []map[string]string{{"old": "oak", "new": "ash"}}, "minor": true}, nil); res.IsError {
		t.Fatal(text(res))
	}
	acts, _ := a.Activities(idea.ID)
	reads, _ := a.Reads(idea.ID)
	if len(acts) != 2 || acts[0].Role != store.RoleCLI || acts[0].AgentID == acts[1].AgentID || len(reads) != 1 || reads[0].AgentID != acts[1].AgentID {
		t.Errorf("activities = %+v, reads = %+v", acts, reads)
	}
	if res := call(t, one, "add_file", map[string]any{"path": "/tmp/x.log"}, nil); res.IsError || !strings.Contains(text(res), "http://test/mcp/files/") {
		t.Errorf("add_file: %s", text(res))
	}

	// Agent memos are read-only for them.
	m, err := a.CreateMemoOfKind(app.Caller{IdeaID: idea.ID, Role: store.RoleControl}, "Notes", "x", store.KindNotes, nil, app.MemoReport{})
	if err != nil {
		t.Fatal(err)
	}
	if res := call(t, one, "edit_memo", map[string]any{"memo_id": m.ID, "edits": []map[string]string{{"old": "x", "new": "y"}}, "minor": true}, nil); !res.IsError {
		t.Error("a CLI session changed an agent memo")
	}

	// One that ends stays, as it touched a memo.
	one.Close()
	waitCLI(t, a, idea.ID, "the first session closed", func(cs []store.CLISession) bool {
		return len(cs) == 2 && !cs[0].Connected() && cs[1].Connected()
	})

	// Revoking the key closes the others, and keeps new ones out.
	got, _ := a.Idea(idea.ID)
	if err := a.RevokeCLIKey(idea.ID, got.CLIKeys[0].ID); err != nil {
		t.Fatal(err)
	}
	waitCLI(t, a, idea.ID, "both closed", func(cs []store.CLISession) bool { return len(cs) == 2 && !cs[1].Connected() })
	if _, err := connectCLI(t, l, key, ""); err == nil {
		t.Error("connected with a revoked key")
	}
	if err := a.RemoveCLISession(idea.ID, ""); err != nil {
		t.Fatal(err)
	}
	waitCLI(t, a, idea.ID, "none left", func(cs []store.CLISession) bool { return len(cs) == 0 })
}

// A session that touched no memo is gone once it ends.
func TestCLISessionUntouched(t *testing.T) {
	a, _, h, idea := setup(t)
	l := serve(t, h)
	cs, err := connectCLI(t, l, cliKey(t, a, idea.ID), "")
	if err != nil {
		t.Fatal(err)
	}
	waitCLI(t, a, idea.ID, "connected", func(cs []store.CLISession) bool { return len(cs) == 1 && cs[0].DisplayName() == "laptop" })
	call(t, cs, "get_idea", nil, nil)
	cs.Close()
	waitCLI(t, a, idea.ID, "forgotten", func(cs []store.CLISession) bool { return len(cs) == 0 })
}

// Leaving questions out keeps a memo's, an empty list removes them. A string,
// as the tools took it before, is refused.
func TestQuestions(t *testing.T) {
	a, _, h, idea := setup(t)
	cs, err := connectCLI(t, serve(t, h), cliKey(t, a, idea.ID), "/home/me/dev/x")
	if err != nil {
		t.Fatal(err)
	}
	var memo struct {
		MemoID    string   `json:"memo_id"`
		Questions []string `json:"questions"`
	}
	call(t, cs, "create_memo", map[string]any{"title": "T", "content": "x", "minor": true, "questions": []string{"A?", "B?\n- x\n- y"}}, &memo)
	id := memo.MemoID
	edit := func(questions any) *mcp.CallToolResult {
		t.Helper()
		args := map[string]any{"memo_id": id, "minor": true, "title": "T"}
		if questions != nil {
			args["questions"] = questions
		}
		return call(t, cs, "edit_memo", args, nil)
	}
	check := func(what string, want ...string) {
		t.Helper()
		memo.Questions = nil
		call(t, cs, "get_memo", map[string]any{"memo_id": id}, &memo)
		if !slices.Equal(memo.Questions, want) {
			t.Errorf("%s: questions = %q, want %q", what, memo.Questions, want)
		}
	}
	check("created", "A?", "B?\n- x\n- y")
	edit(nil)
	check("left out", "A?", "B?\n- x\n- y")
	for _, bad := range []any{"A?", "", []string{"1. A?"}} {
		res := edit(bad)
		if !res.IsError {
			t.Errorf("questions %q accepted", bad)
		}
		t.Logf("questions %q: %s", bad, text(res))
	}
	check("refused", "A?", "B?\n- x\n- y")
	edit([]string{"B?"})
	check("replaced", "B?")
	edit([]string{})
	check("emptied")
}
