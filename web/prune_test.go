package web

import (
	"fmt"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// Each circle says which prune button removes its agent, and the one that
// counts the inactive agents how many of them "Prune idle" removes.
func TestPruneMarks(t *testing.T) {
	b := legendBackend(t)
	b.agents["i1"][0].Status = store.StatusIdle
	b.agents["i1"] = append(b.agents["i1"], store.AgentRecord{ID: "cut", IdeaID: "i1", Role: store.RoleSubagent, Status: store.StatusSuspended, Task: "cut", Runner: "devvm"})
	b.prunable = map[string][]string{"i1": {"vmdone", "vmfail", "vmidle"}}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	for id, want := range map[string]string{"control": "now", "hostrun": "later", "waiting": "later", "cut": "later", "vmdone": "idle", "vmfail": "idle"} {
		if c := circle(t, body, id); !strings.Contains(c, `data-goes="`+want+`"`) {
			t.Errorf("%s: not data-goes=%q:\n%s", id, want, c)
		}
	}
	_, pale, _ := strings.Cut(body, `id="inactive-of-devvm"`)
	pale, _, _ = strings.Cut(pale, "</button>")
	if !strings.Contains(pale, `data-goes="idle"`) || !strings.Contains(pale, `<span data-count-idle>3/</span>4`) {
		t.Errorf("count of the inactive agents:\n%s", pale)
	}
}

func TestPruneLists(t *testing.T) {
	agents := func(status string, n int) (vs []agentView) {
		for i := range n {
			vs = append(vs, agentView{ID: fmt.Sprint(status, i), Task: fmt.Sprint(status, i), Status: status, Prunable: status == store.StatusIdle})
		}
		return vs
	}
	control := func(status string) *agentView {
		return &agentView{Control: true, Task: "Control agent", Status: status}
	}
	str := func(l pruneList) string {
		part := func(n pruneNames) string {
			if n.Rest != "" {
				return fmt.Sprintf("%s ⧗ %s: %d", n.Title, n.Rest, len(n.Agents)+n.More)
			}
			return fmt.Sprintf("%s: %d", n.Title, len(n.Agents)+n.More)
		}
		return part(l.Waits) + " | " + part(l.Goes) + " | " + l.Footer
	}
	const next = " | Your next input starts a new control agent."
	for _, c := range []struct {
		control                  string
		running, suspended, idle int
		wantIdle, wantAll        string
	}{
		{store.StatusIdle, 4, 0, 4,
			": 0 | Removes 4 idle agents: 4 | The 4 running agents and the control agent stay.",
			"Waits for 4 running ⧗ agents: 4 | Then removes them and 5 others: 5" + next},
		{store.StatusRunning, 0, 0, 1,
			": 0 | Removes 1 idle agent: 1 | The control agent stays.",
			"Waits for 1 running ⧗ agent: 1 | Then removes it and 1 other: 1" + next},
		{store.StatusIdle, 1, 2, 13,
			": 0 | Removes 13 idle agents: 13 | The running agent, the 2 suspended agents and the control agent stay.",
			"Waits for 1 running ⧗ and 2 suspended agents: 3 | Then removes them and 14 others: 14" + next},
		{store.StatusIdle, 0, 1, 1,
			": 0 | Removes 1 idle agent: 1 | The suspended agent and the control agent stay.",
			"Waits for 1 suspended ⧗ agent: 1 | Then removes it and 2 others: 2" + next},
		{store.StatusRunning, 2, 0, 0, "",
			"Waits for 3 running ⧗ agents: 3 | Then removes them: 0" + next},
		{store.StatusIdle, 0, 0, 2,
			": 0 | Removes 2 idle agents: 2 | The control agent stays.",
			": 0 | Removes 3 agents: 3" + next},
	} {
		p := ideaPage{Control: control(c.control), Active: agents(store.StatusRunning, c.running),
			Idle: append(agents(store.StatusSuspended, c.suspended), agents(store.StatusIdle, c.idle)...)}
		if got := str(p.PruneIdle()); c.wantIdle != "" && got != c.wantIdle {
			t.Errorf("idle:\n got %q\nwant %q", got, c.wantIdle)
		}
		if got := str(p.PruneAll()); got != c.wantAll {
			t.Errorf("all:\n got %q\nwant %q", got, c.wantAll)
		}
	}
	if l := (ideaPage{Idle: agents(store.StatusIdle, 15)}).PruneIdle(); len(l.Goes.Agents) != pruneListMax || l.Goes.More != 15-pruneListMax || l.Footer != "" {
		t.Errorf("15 agents: %d and %d more, footer %q", len(l.Goes.Agents), l.Goes.More, l.Footer)
	}
}
