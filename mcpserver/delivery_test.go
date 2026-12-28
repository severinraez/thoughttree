package mcpserver

import (
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/app"
)

// send_to_agent says whether the message was passed on, and list_agents how
// many messages an agent has not read.
func TestDelivery(t *testing.T) {
	_, f, h, _ := setup(t)
	f.mu.Lock()
	f.hold = "keep working"
	f.mu.Unlock()
	cs := connect(t, h, f.token(t, 0))
	var out spawnOutput
	call(t, cs, "spawn_agent", map[string]any{"result_in": "new", "task": "t", "note": "keep working"}, &out)
	f.token(t, 1) // its turn has begun
	res := call(t, cs, "send_to_agent", map[string]any{"result_in": "new", "agent_id": out.AgentID, "note": "more"}, nil)
	if got := text(res); !strings.HasPrefix(got, "Queued: agent "+out.AgentID+" is only starting") || !strings.HasSuffix(got, "Its answer will reach you as a message.") {
		t.Errorf("send_to_agent = %q", got)
	}
	var listed listAgentsOutput
	call(t, cs, "list_agents", nil, &listed)
	for _, ag := range listed.Agents {
		if want := map[string]int{"subagent": 1}[ag.Role]; ag.Unread != want {
			t.Errorf("%s: %d unread messages, want %d", ag.Role, ag.Unread, want)
		}
	}
}

func TestDescribeDelivery(t *testing.T) {
	for _, tt := range []struct {
		d    app.Delivery
		stop bool
		want string
	}{
		{app.DeliveryStarts, false, "Passed on to agent a1, which starts"},
		{app.DeliveryPassed, true, "Passed on to agent a1, which is working"},
		{app.DeliveryAfterHandover, false, "Queued: agent a1 writes its handover"},
		{app.DeliveryNextTurn, false, "Queued, not passed on"},
		{app.DeliveryNextTurn, true, "Queued, not passed on"},
	} {
		got := describeDelivery("a1", tt.d, tt.stop)
		if !strings.HasPrefix(got, tt.want) {
			t.Errorf("%d: %q, want it to start with %q", tt.d, got, tt.want)
		}
		if notStopped := strings.Contains(got, "Nothing was stopped"); notStopped != (tt.stop && tt.d == app.DeliveryNextTurn) {
			t.Errorf("%d, stop %t: %q", tt.d, tt.stop, got)
		}
	}
}
