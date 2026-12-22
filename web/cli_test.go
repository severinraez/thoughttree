package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func cliBackend() *fakeBackend {
	b := houseBackend()
	b.transcriptEvents = make(chan struct{})
	at := time.Now().Add(-time.Hour)
	b.cli = []store.CLISession{
		{ID: "c1", IdeaID: "i1", KeyID: "k1", KeyName: "house", Dir: "/src/house", Client: "claude-code 2.1", Created: at, LastUsed: at, Ended: at.Add(time.Minute)},
		{ID: "c2", IdeaID: "i1", KeyID: "k1", KeyName: "house", Dir: "/src/house", Created: at, LastUsed: at},
		{ID: "c3", IdeaID: "i1", KeyID: "k1", Name: "<shed>", KeyName: "house", Dir: "/src/shed", Created: at, LastUsed: at},
	}
	b.activities = []store.Activity{{Time: time.Now(), MemoID: "m3", Kind: store.ActivityUpdated, AgentID: "c1", Role: store.RoleCLI}}
	b.reads = []store.MemoRead{{AgentID: "c1", MemoID: "m1"}, {AgentID: "c2", MemoID: "m2"}}
	return b
}

// The page shows the sessions apart from the agents, and names them as the
// authors of their changes.
func TestPageShowsCLISessions(t *testing.T) {
	b := cliBackend()
	b.ideas[0].CLIKeys = []store.CLIKey{{ID: "k1", Name: "my <laptop>", Dir: "/src/house"}, {ID: "k2"}}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	for _, want := range []string{
		`data-session="/ideas/i1/cli/c1"`,
		`aria-label="CLI session house, started`,
		`aria-label="CLI session &lt;shed&gt;, connected"`,
		`<span aria-hidden="true">H</span>`,
		`<span aria-hidden="true">S</span>`,
		`Remove closed <span class="tabular-nums text-stone-400">1</span>`,
		`data-open-session="session-c1"`,
		`Show this CLI session`,
		"2 sessions connected",
		"Not used yet",
		`action="/ideas/i1/settings/cli/k2/revoke"`,
		`action="/ideas/i1/settings/cli/k1/rename"`,
		`my &lt;laptop&gt;</p>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Index(body, `id="session-c1"`) < strings.Index(body, `id="session-c2"`) {
		t.Error("the closed session comes before a connected one")
	}

	b.cli = nil
	body = get(t, Handler(b), "/ideas/i1").Body.String()
	if !strings.Contains(body, "Former CLI session") || strings.Contains(body, `aria-label="CLI sessions"`) {
		t.Error("a removed session is not shown as a former one")
	}
}

// The tooltip lists the memos the session touched, and no others.
func TestCLISessionTooltip(t *testing.T) {
	b := cliBackend()
	h := Handler(b)
	body := stream(t, b, "/ideas/i1/cli/c1", "", func() {
		b.transcriptEvents <- struct{}{}
		b.mu.Lock()
		b.reads = append(b.reads, store.MemoRead{AgentID: "c1", MemoID: "m2"})
		b.mu.Unlock()
		b.transcriptEvents <- struct{}{}
		time.Sleep(50 * time.Millisecond)
	})
	heads := strings.Split(body, "event: head\n")[1:]
	if len(heads) != 2 || !hasChip(heads[0], "m3") || !hasChip(heads[0], "m1") || hasChip(heads[0], "m2") || !hasChip(heads[1], "m2") {
		t.Errorf("want two heads, the second with m2 too:\n%s", body)
	}
	for _, want := range []string{"/src/house", "claude-code 2.1", "closed", "stays in your CLI", ">updated<", ">read<", "/cli/c1/remove"} {
		if !strings.Contains(body, want) {
			t.Errorf("tooltip lacks %q", want)
		}
	}
	if body := stream(t, b, "/ideas/i1/cli/c3", "", func() { time.Sleep(50 * time.Millisecond) }); !strings.Contains(body, "not opened or changed a memo yet") || strings.Contains(body, "/remove") {
		t.Errorf("a connected session without memos:\n%s", body)
	}
	if w := get(t, h, "/ideas/i1/cli/nope"); w.Code != http.StatusNotFound {
		t.Errorf("unknown session: status %d", w.Code)
	}
}

func TestCLIActions(t *testing.T) {
	b := cliBackend()
	h := Handler(b)
	if w := post(t, h, "/ideas/i1/settings/cli", url.Values{"name": {"laptop"}}); w.Code != http.StatusOK || w.Body.String() != "claude mcp add <key>" || w.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("add key: %d %q %v", w.Code, w.Body, w.Header())
	}
	post(t, h, "/ideas/i1/settings/cli/k1/rename", url.Values{"name": {"work"}})
	post(t, h, "/ideas/i1/settings/cli/k1/revoke", nil)
	post(t, h, "/ideas/i1/cli/c1/rename", url.Values{"name": {"IDE"}})
	post(t, h, "/ideas/i1/cli/c1/remove", nil)
	post(t, h, "/ideas/i1/cli/remove", nil)
	if want := []string{"add i1 laptop", "name i1/k1=work", "revoke i1/k1", "rename i1/c1=IDE", "remove i1/c1", "remove i1/"}; !slices.Equal(b.cliCalls, want) {
		t.Errorf("calls = %v, want %v", b.cliCalls, want)
	}
}
