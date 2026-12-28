package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/store"
)

// fakeStarter answers every turn with "ok" at once and remembers the
// configurations, so the test can take the agents' tokens from them.
type fakeStarter struct {
	mu   sync.Mutex
	cfgs []agents.Config
	hold string // a new session whose prompt has this works until it is cancelled
}

func (f *fakeStarter) New(ctx context.Context, cfg agents.Config, prompt string) (app.Session, string, agents.Usage, error) {
	f.mu.Lock()
	f.cfgs = append(f.cfgs, cfg)
	hold := f.hold != "" && strings.Contains(prompt, f.hold)
	f.mu.Unlock()
	if hold {
		<-ctx.Done()
		return nil, "", agents.Usage{}, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return fakeSession(fmt.Sprintf("s%d", len(f.cfgs))), "ok", agents.Usage{}, nil
}

func (f *fakeStarter) Resume(cfg agents.Config, id string) app.Session { return fakeSession(id) }

func (f *fakeStarter) Exists(cfg agents.Config, id string) bool { return true }

// token returns the bearer token of the i-th session created.
func (f *fakeStarter) token(t *testing.T, i int) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		n := len(f.cfgs)
		var cfg agents.Config
		if i < n {
			cfg = f.cfgs[i]
		}
		f.mu.Unlock()
		if i < n {
			var c struct {
				MCPServers map[string]struct {
					Headers map[string]string `json:"headers"`
				} `json:"mcpServers"`
			}
			if err := json.Unmarshal([]byte(cfg.MCPConfig), &c); err != nil {
				t.Fatal(err)
			}
			return strings.TrimPrefix(c.MCPServers["thoughttree"].Headers["Authorization"], "Bearer ")
		}
		if time.Now().After(deadline) {
			t.Fatalf("no session %d", i)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type fakeSession string

func (s fakeSession) ID() string { return string(s) }
func (s fakeSession) Send(ctx context.Context, prompt string) (string, agents.Usage, error) {
	return "ok", agents.Usage{}, nil
}

func setup(t *testing.T) (*app.App, *fakeStarter, http.Handler, store.Idea) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeStarter{}
	a, err := app.New(app.Options{Store: st, Starter: f, MCPURL: "http://test/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(a)
	t.Cleanup(a.Close)
	idea, err := a.StartIdea("What does a house need?", nil)
	if err != nil {
		t.Fatal(err)
	}
	return a, f, h, idea
}

func connect(t *testing.T, h http.Handler, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:             "http://localhost/mcp",
		HTTPClient:           &http.Client{Transport: handlerTransport{h: h, token: token}},
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
	}
	slices.Sort(names)
	return names
}

// call calls a tool and decodes its structured output into out, if given.
func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if out != nil && !res.IsError {
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s output: %v", name, err)
		}
	}
	return res
}

func text(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestControlTools(t *testing.T) {
	a, f, h, idea := setup(t)
	cs := connect(t, h, f.token(t, 0))

	want := []string{"archive_memos", "cancel_agent", "create_memo", "edit_memo", "finish_work", "get_idea", "get_image", "get_memo", "link_memos",
		"list_agents", "search_memos", "send_to_agent", "spawn_agent", "update_memo"}
	if got := toolNames(t, cs); !slices.Equal(got, want) {
		t.Errorf("control tools = %v", got)
	}

	var created struct {
		MemoID string `json:"memo_id"`
	}
	if res := call(t, cs, "create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": "Parts", "content": "- door\n- balcony"}, &created); res.IsError || created.MemoID == "" {
		t.Fatalf("create_memo: %s", text(res))
	}
	var child struct {
		MemoID string `json:"memo_id"`
	}
	call(t, cs, "create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": "Balcony", "content": "x", "link_to": []string{created.MemoID}}, &child)

	var parent struct {
		Version int `json:"version"`
	}
	call(t, cs, "get_memo", map[string]any{"memo_id": created.MemoID}, &parent)
	if res := call(t, cs, "update_memo", map[string]any{"input_ids": []string{}, "minor": true, "memo_id": created.MemoID, "version": parent.Version, "content": "- door\n- window\n- balcony"}, nil); res.IsError {
		t.Fatalf("update_memo: %s", text(res))
	}
	var memo struct {
		Title   string `json:"title"`
		Content string `json:"content"`
		Links   []link `json:"links"`
	}
	call(t, cs, "get_memo", map[string]any{"memo_id": created.MemoID}, &memo)
	if memo.Title != "Parts" || !strings.Contains(memo.Content, "window") || !slices.Equal(memo.Links, []link{{ID: child.MemoID}}) {
		t.Errorf("get_memo = %+v", memo)
	}

	var ideaOut struct {
		Title  string `json:"title"`
		Inputs []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"inputs"`
		Memos []struct{ ID string } `json:"memos"`
	}
	call(t, cs, "get_idea", nil, &ideaOut)
	if ideaOut.Title != idea.Title || len(ideaOut.Memos) != 2 || len(ideaOut.Inputs) != 1 || ideaOut.Inputs[0].ID != idea.Inputs[0].ID {
		t.Errorf("get_idea = %+v", ideaOut)
	}

	var found struct {
		Memos []struct{ ID string } `json:"memos"`
	}
	call(t, cs, "search_memos", map[string]any{"query": "WINDOW"}, &found)
	if len(found.Memos) != 1 || found.Memos[0].ID != created.MemoID {
		t.Errorf("search_memos = %+v", found)
	}

	if res := call(t, cs, "spawn_agent", map[string]any{"result_in": "new", "task": "t", "note": "p", "tools": []string{"Agent"}}, nil); !res.IsError {
		t.Error("spawn_agent with tool Agent succeeded")
	}
	var spawned struct {
		AgentID string `json:"agent_id"`
	}
	call(t, cs, "spawn_agent", map[string]any{"result_in": "new", "task": "alternatives", "inputs": []string{ideaOut.Inputs[0].ID}, "note": "Research balcony alternatives.", "tools": []string{"WebSearch"}, "memo_id": child.MemoID}, &spawned)
	if spawned.AgentID == "" {
		t.Fatal("no agent ID")
	}
	var list struct {
		Agents []struct {
			ID     string `json:"id"`
			Role   string `json:"role"`
			Task   string `json:"task"`
			MemoID string `json:"memo_id"`
		} `json:"agents"`
	}
	call(t, cs, "list_agents", nil, &list)
	if len(list.Agents) != 2 || list.Agents[1].ID != spawned.AgentID || list.Agents[1].MemoID != child.MemoID {
		t.Errorf("list_agents = %+v", list)
	}

	if res := call(t, cs, "finish_work", map[string]any{"summary": "all done"}, nil); res.IsError {
		t.Fatalf("finish_work: %s", text(res))
	}
	recs, err := a.Agents(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recs[0].Status != store.StatusFinished || recs[0].Result != "all done" {
		t.Errorf("control record after finish_work = %+v", recs[0])
	}
}

// A control agent that updates a memo the user wrote to in the meantime is
// told so, and can reconcile and try again.
func TestUpdateMemoConflict(t *testing.T) {
	a, f, h, idea := setup(t)
	cs := connect(t, h, f.token(t, 0))

	type memoVersion struct {
		MemoID  string `json:"memo_id"`
		Version int    `json:"version"`
	}
	var created memoVersion
	call(t, cs, "create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": "Parts", "content": "old"}, &created)
	if created.Version != 1 {
		t.Fatalf("create_memo version = %d; want 1", created.Version)
	}
	if err := a.Input(idea.ID, created.MemoID, "", "add a balcony", nil); err != nil {
		t.Fatal(err)
	}

	update := func(version int, content string, out any) *mcp.CallToolResult {
		return call(t, cs, "update_memo", map[string]any{"input_ids": []string{}, "minor": true, "memo_id": created.MemoID, "version": version, "content": content}, out)
	}
	res := update(created.Version, "clobbered", nil)
	if !res.IsError || !strings.Contains(text(res), "get_memo") {
		t.Fatalf("stale update: IsError %v, text %q; want an error that points to get_memo", res.IsError, text(res))
	}

	var memo struct {
		Version int    `json:"version"`
		Content string `json:"content"`
		Inputs  []struct {
			Text string `json:"text"`
		} `json:"inputs"`
	}
	call(t, cs, "get_memo", map[string]any{"memo_id": created.MemoID}, &memo)
	if memo.Content != "old" || len(memo.Inputs) != 1 {
		t.Fatalf("after refused update: %+v", memo)
	}

	// The version an update returns is good for the next one.
	var updated memoVersion
	if res := update(memo.Version, "balcony", &updated); res.IsError {
		t.Fatalf("update after re-reading: %s", text(res))
	}
	if res := update(updated.Version, "balcony, door", nil); res.IsError {
		t.Fatalf("second update: %s", text(res))
	}
}

// A subagent sees the query tools and the memo tools, whose report fields it
// must fill in, but none of the control tools.
func TestSubagentTools(t *testing.T) {
	_, f, h, _ := setup(t)
	control := connect(t, h, f.token(t, 0))
	call(t, control, "spawn_agent", map[string]any{"result_in": "new", "task": "t", "note": "p"}, nil)

	sub := connect(t, h, f.token(t, 1))
	if got := toolNames(t, sub); !slices.Equal(got, []string{"add_file", "add_image", "create_memo", "edit_memo", "get_file", "get_idea", "get_image", "get_memo", "link_memos", "list_helper_changes", "search_memos", "update_memo"}) {
		t.Errorf("subagent tools = %v", got)
	}
	if res := call(t, sub, "get_idea", nil, nil); res.IsError {
		t.Errorf("get_idea: %s", text(res))
	}
	tools, err := sub.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name != "create_memo" && tool.Name != "update_memo" && tool.Name != "edit_memo" {
			continue
		}
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			Required []string `json:"required"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"status", "summary", "input_ids"} {
			if !slices.Contains(schema.Required, field) {
				t.Errorf("%s: %s is not required; required = %v", tool.Name, field, schema.Required)
			}
		}
	}
	// Its turn is over (the fake answers at once), so it may not write.
	args := map[string]any{"title": "x", "content": "y", "link_to": []string{}, "input_ids": []string{}, "minor": true, "status": "answer", "summary": "s"}
	res, err := sub.CallTool(context.Background(), &mcp.CallToolParams{Name: "create_memo", Arguments: args})
	if err == nil && (!res.IsError || !strings.Contains(text(res), "not working")) {
		t.Errorf("create_memo after the turn: IsError %v, %q", res.IsError, text(res))
	}
	if res, err := sub.CallTool(context.Background(), &mcp.CallToolParams{Name: "archive_memos", Arguments: map[string]any{"memo_ids": []string{}}}); err == nil && !res.IsError {
		t.Error("subagent called archive_memos")
	}
}

func TestUnknownToken(t *testing.T) {
	_, _, h, _ := setup(t)
	for _, auth := range []string{"", "Bearer nope"} {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("Authorization %q: status %d", auth, rec.Code)
		}
	}
}

// Both roles see an image of their idea as an image, by the name or the URL
// in its reference.
func TestGetImage(t *testing.T) {
	a, f, h, idea := setup(t)
	control := connect(t, h, f.token(t, 0))
	call(t, control, "spawn_agent", map[string]any{"result_in": "new", "task": "t", "note": "p"}, nil)
	sub := connect(t, h, f.token(t, 1))

	var door bytes.Buffer
	if err := png.Encode(&door, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := a.Input(idea.ID, "", "", "![a door](ref)", map[string]store.Attachment{"ref": {Data: door.Bytes()}}); err != nil {
		t.Fatal(err)
	}
	idea, err := a.Idea(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	url := strings.TrimSuffix(strings.TrimPrefix(idea.Inputs[1].Text, "![a door]("), ")")
	name := path.Base(url)

	for role, cs := range map[string]*mcp.ClientSession{"control": control, "subagent": sub} {
		for _, arg := range []string{name, url} {
			res := call(t, cs, "get_image", map[string]any{"name": arg}, nil)
			if res.IsError || len(res.Content) != 1 {
				t.Errorf("%s: get_image %s: %s", role, arg, text(res))
				continue
			}
			img, ok := res.Content[0].(*mcp.ImageContent)
			if !ok || img.MIMEType != "image/png" || !bytes.Equal(img.Data, door.Bytes()) {
				t.Errorf("%s: get_image %s = %T %+v", role, arg, res.Content[0], res.Content[0])
			}
		}
		for _, arg := range []string{"", "00000000.png", "../idea.json"} {
			if res := call(t, cs, "get_image", map[string]any{"name": arg}, nil); !res.IsError || !strings.Contains(text(res), "has no image") {
				t.Errorf("%s: get_image %q: IsError %v, %q; want an error that says how to name an image", role, arg, res.IsError, text(res))
			}
		}
	}
}

func TestArchivedMemos(t *testing.T) {
	a, f, h, idea := setup(t)
	cs := connect(t, h, f.token(t, 0))
	var root, gone struct {
		MemoID string `json:"memo_id"`
	}
	call(t, cs, "create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": "Root", "content": "house"}, &root)
	call(t, cs, "create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": "Gone", "content": "house", "link_to": []string{root.MemoID}}, &gone)
	if err := a.ArchiveMemo(idea.ID, gone.MemoID); err != nil {
		t.Fatal(err)
	}

	type ref struct {
		ID         string    `json:"id"`
		Links      []link    `json:"links"`
		ArchivedAt time.Time `json:"archived_at"`
	}
	var listed struct {
		Memos []ref `json:"memos"`
	}
	call(t, cs, "get_idea", nil, &listed)
	if len(listed.Memos) != 1 || listed.Memos[0].ID != root.MemoID || len(listed.Memos[0].Links) != 0 {
		t.Errorf("get_idea = %+v; want only root, without links", listed)
	}
	listed.Memos = nil
	call(t, cs, "get_idea", map[string]any{"archived": true}, &listed)
	if len(listed.Memos) != 2 || !slices.Equal(listed.Memos[0].Links, []link{{gone.MemoID, true}}) ||
		listed.Memos[1].ArchivedAt.IsZero() || !listed.Memos[0].ArchivedAt.IsZero() {
		t.Errorf("get_idea(archived) = %+v", listed)
	}
	listed.Memos = nil
	call(t, cs, "search_memos", map[string]any{"query": "house"}, &listed)
	if len(listed.Memos) != 1 {
		t.Errorf("search_memos = %+v; want only root", listed)
	}
	listed.Memos = nil
	call(t, cs, "search_memos", map[string]any{"query": "house", "archived": true}, &listed)
	if len(listed.Memos) != 2 {
		t.Errorf("search_memos(archived) = %+v; want both", listed)
	}

	var memo struct {
		Version    int       `json:"version"`
		Links      []link    `json:"links"`
		ArchivedAt time.Time `json:"archived_at"`
	}
	call(t, cs, "get_memo", map[string]any{"memo_id": gone.MemoID}, &memo)
	if memo.ArchivedAt.IsZero() || len(memo.Links) != 0 {
		t.Errorf("get_memo = %+v; want archived, without links", memo)
	}
	call(t, cs, "get_memo", map[string]any{"memo_id": gone.MemoID, "archived": true}, &memo)
	if !slices.Equal(memo.Links, []link{{root.MemoID, true}}) {
		t.Errorf("get_memo(archived) links = %+v", memo.Links)
	}

	res := call(t, cs, "update_memo", map[string]any{"input_ids": []string{}, "minor": true, "memo_id": gone.MemoID, "version": memo.Version, "content": "x"}, nil)
	if !res.IsError || !strings.Contains(text(res), "archived") {
		t.Errorf("update_memo of an archived memo: %s", text(res))
	}
	if res := call(t, cs, "link_memos", map[string]any{"a": root.MemoID, "b": gone.MemoID}, nil); !res.IsError {
		t.Errorf("link_memos to an archived memo: %s", text(res))
	}
}

func TestArchiveMemosTool(t *testing.T) {
	a, f, h, idea := setup(t)
	cs := connect(t, h, f.token(t, 0))
	var root, gone, old struct {
		MemoID string `json:"memo_id"`
	}
	call(t, cs, "create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": "Root", "content": "x"}, &root)
	call(t, cs, "create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": "Gone", "content": "x", "link_to": []string{root.MemoID}}, &gone)
	call(t, cs, "create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": "Old", "content": "x"}, &old)
	if err := a.ArchiveMemo(idea.ID, old.MemoID); err != nil {
		t.Fatal(err)
	}

	if res := call(t, cs, "archive_memos", map[string]any{"memo_ids": []string{gone.MemoID, "00000000"}}, nil); !res.IsError || !strings.Contains(text(res), "Nothing was archived") {
		t.Errorf("archive_memos with an unknown ID: %s", text(res))
	}
	var out struct {
		Archived        []string `json:"archived"`
		AlreadyArchived []string `json:"already_archived"`
	}
	if res := call(t, cs, "archive_memos", map[string]any{"memo_ids": []string{gone.MemoID, old.MemoID}}, &out); res.IsError {
		t.Fatalf("archive_memos: %s", text(res))
	}
	if !slices.Equal(out.Archived, []string{gone.MemoID}) || !slices.Equal(out.AlreadyArchived, []string{old.MemoID}) {
		t.Errorf("archive_memos = %+v", out)
	}
	var memo struct {
		ArchivedAt time.Time `json:"archived_at"`
		ArchivedBy string    `json:"archived_by"`
	}
	call(t, cs, "get_memo", map[string]any{"memo_id": gone.MemoID}, &memo)
	if memo.ArchivedAt.IsZero() || memo.ArchivedBy == "" || memo.ArchivedBy == "user" {
		t.Errorf("get_memo(gone) = %+v; want archived by the control agent", memo)
	}
	memo.ArchivedBy = ""
	call(t, cs, "get_memo", map[string]any{"memo_id": old.MemoID}, &memo)
	if memo.ArchivedBy != "user" {
		t.Errorf("get_memo(old) archived_by = %q; want user", memo.ArchivedBy)
	}
	// Again: nothing archived now, no error.
	out.Archived, out.AlreadyArchived = nil, nil
	if res := call(t, cs, "archive_memos", map[string]any{"memo_ids": []string{gone.MemoID}}, &out); res.IsError || out.Archived == nil || len(out.Archived) != 0 {
		t.Errorf("archive_memos again = %+v, %s", out, text(res))
	}
}

// get_memo with since_version leaves out what the agent has seen.
func TestGetMemoSinceVersion(t *testing.T) {
	a, f, h, idea := setup(t)
	cs := connect(t, h, f.token(t, 0))
	var created struct {
		MemoID  string `json:"memo_id"`
		Version int    `json:"version"`
	}
	call(t, cs, "create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": "Parts", "content": "door", "status": "answer"}, &created)
	if err := a.Input(idea.ID, created.MemoID, "", "older", nil); err != nil {
		t.Fatal(err)
	}

	type memo struct {
		Version   int    `json:"version"`
		Unchanged bool   `json:"unchanged"`
		Title     string `json:"title"`
		Content   string `json:"content"`
		Status    string `json:"status"`
		Inputs    []struct {
			Text string `json:"text"`
		} `json:"inputs"`
	}
	get := func(since int) memo {
		t.Helper()
		var m memo
		call(t, cs, "get_memo", map[string]any{"memo_id": created.MemoID, "since_version": since}, &m)
		return m
	}
	full := get(0)
	if full.Unchanged || full.Content != "door" || full.Status != "answer" || len(full.Inputs) != 1 {
		t.Fatalf("full read: %+v", full)
	}
	if m := get(full.Version); !m.Unchanged || m.Content != "" || m.Title != "" || len(m.Inputs) != 0 || m.Version != full.Version {
		t.Errorf("read of the same version: %+v", m)
	}

	// A new input is listed alone; the content is still left out.
	if err := a.Input(idea.ID, created.MemoID, "", "newer", nil); err != nil {
		t.Fatal(err)
	}
	if m := get(full.Version); !m.Unchanged || len(m.Inputs) != 1 || m.Inputs[0].Text != "newer" {
		t.Errorf("after an input: %+v", m)
	}

	// A change to the content brings it back.
	var updated struct {
		Version int `json:"version"`
	}
	call(t, cs, "update_memo", map[string]any{"input_ids": []string{}, "minor": true, "memo_id": created.MemoID, "version": full.Version + 1, "content": "door, window"}, &updated)
	if m := get(full.Version); m.Unchanged || m.Content != "door, window" || m.Title != "Parts" || m.Status != "answer" {
		t.Errorf("after an update: %+v", m)
	}
	if m := get(updated.Version); !m.Unchanged {
		t.Errorf("read of the updated version: %+v", m)
	}
}

// A memo with a link to a heading it doesn't have is saved, with a warning.
func TestChapterLinkWarning(t *testing.T) {
	_, f, h, _ := setup(t)
	cs := connect(t, h, f.token(t, 0))
	var out struct {
		MemoID  string `json:"memo_id"`
		Version int    `json:"version"`
		Warning string `json:"warning"`
	}
	call(t, cs, "create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": "T", "content": "see [B](#b)\n\n## A"}, &out)
	if out.MemoID == "" || !strings.Contains(out.Warning, "#b") || !strings.Contains(out.Warning, "#a") {
		t.Fatalf("create_memo: %+v", out)
	}
	edit := func(old, new string) string {
		t.Helper()
		out.Warning = ""
		call(t, cs, "edit_memo", map[string]any{"input_ids": []string{}, "minor": true, "memo_id": out.MemoID, "edits": []map[string]string{{"old": old, "new": new}}}, &out)
		return out.Warning
	}
	if w := edit("## A", "## B"); w != "" {
		t.Errorf("link is right now, got warning %q", w)
	}
	if w := edit("## B", "## C"); !strings.Contains(w, "#b") {
		t.Errorf("heading renamed, got warning %q", w)
	}
}

// A change names the user input it is for and what changed; without that, or
// with a heading that is not there, it is refused.
func TestMemoChangeFields(t *testing.T) {
	a, f, h, idea := setup(t)
	cs := connect(t, h, f.token(t, 0))
	args := func(extra map[string]any) map[string]any {
		m := map[string]any{"title": "Doors", "content": "## Oak\n\nx", "input_ids": []string{idea.Inputs[0].ID}}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	if res := call(t, cs, "create_memo", args(nil), nil); !res.IsError || !strings.Contains(text(res), "minor") {
		t.Errorf("without changes: %q", text(res))
	}
	if res := call(t, cs, "create_memo", args(map[string]any{"changes": []map[string]string{{"heading": "Steel", "note": "n"}}}), nil); !res.IsError || !strings.Contains(text(res), `"Oak"`) {
		t.Errorf("with an unknown heading: %q", text(res))
	}
	if res := call(t, cs, "create_memo", args(map[string]any{"changes": []map[string]string{{"heading": "Oak", "note": "Dearer"}}}), nil); res.IsError {
		t.Fatalf("create_memo: %s", text(res))
	}
	acts, err := a.Activities(idea.ID)
	if err != nil || len(acts) != 1 {
		t.Fatalf("activities = %+v, %v", acts, err)
	}
	if !slices.Equal(acts[0].Inputs, []string{idea.Inputs[0].ID}) || !slices.Equal(acts[0].Notes, []store.ChangeNote{{Chapter: "oak", Note: "Dearer"}}) {
		t.Errorf("activity = %+v", acts[0])
	}
}

// claude names its tool call in the request, by which the app tells the calls
// of helpers from those of their agent.
func TestCallerToolUse(t *testing.T) {
	req := &mcp.CallToolRequest{
		Params: &mcp.CallToolParamsRaw{Meta: mcp.Meta{"claudecode/toolUseId": "toolu_1"}},
		Extra:  &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{Extra: map[string]any{callerKey: app.Caller{AgentID: "a1"}}}},
	}
	c, err := caller(req)
	if err != nil || c.AgentID != "a1" || c.ToolUse != "toolu_1" {
		t.Errorf("caller = %+v, %v", c, err)
	}
	req.Params.Meta = nil
	if c, err = caller(req); err != nil || c.ToolUse != "" {
		t.Errorf("without the ID: caller = %+v, %v", c, err)
	}
}

// get_memo counts as reading the memo; the look at linked memos when a memo is
// saved, and search, do not.
func TestGetMemoRecordsRead(t *testing.T) {
	a, f, h, idea := setup(t)
	cs := connect(t, h, f.token(t, 0))
	create := func(title, content string) string {
		t.Helper()
		var out struct {
			MemoID string `json:"memo_id"`
		}
		call(t, cs, "create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": title, "content": content}, &out)
		return out.MemoID
	}
	doors := create("Doors", "## Oak")
	windows := create("Windows", "see [Oak](#"+doors+"/oak)")
	call(t, cs, "search_memos", map[string]any{"query": "Oak"}, nil)
	for range 2 {
		call(t, cs, "get_memo", map[string]any{"memo_id": windows}, nil)
	}
	reads, err := a.Reads(idea.ID)
	if err != nil || len(reads) != 1 || reads[0].MemoID != windows || reads[0].AgentID == "" {
		t.Errorf("reads = %+v, %v; want one, of %s", reads, err, windows)
	}
}
