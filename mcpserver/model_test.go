package mcpserver

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/store"
)

// spawn_agent and send_to_agent offer the effort levels as an enum, and
// list_agents shows the level that applies. The tools stay the same when the
// user changes the idea's level.
func TestEffort(t *testing.T) {
	a, f, h, idea := setup(t)
	cs := connect(t, h, f.token(t, 0))
	param := spawnParam(t, cs, "effort")
	if got := enum(param); !slices.Equal(got, agents.EffortLevels) {
		t.Errorf("effort enum = %v", got)
	}
	var out spawnOutput
	call(t, cs, "spawn_agent", map[string]any{"result_in": "new", "task": "t", "note": "p", "effort": "high"}, &out)
	if err := a.SetIdeaEffort(idea.ID, store.RoleControl, "low"); err != nil {
		t.Fatal(err)
	}
	levels := func() map[string]string {
		var listed listAgentsOutput
		call(t, cs, "list_agents", nil, &listed)
		m := map[string]string{}
		for _, ag := range listed.Agents {
			m[ag.Role] = ag.Effort
		}
		return m
	}
	if m := levels(); m["subagent"] != "high" || m["control"] != "low" {
		t.Errorf("levels = %v", m)
	}
	if res := call(t, cs, "send_to_agent", map[string]any{"result_in": "new", "agent_id": out.AgentID, "note": "p", "effort": "nope"}, nil); !res.IsError {
		t.Error("send_to_agent with an unknown effort succeeded")
	}
	call(t, cs, "send_to_agent", map[string]any{"result_in": "new", "agent_id": out.AgentID, "note": "p", "effort": "max"}, nil)
	if m := levels(); m["subagent"] != "max" {
		t.Errorf("levels after send_to_agent = %v", m)
	}
	if got := spawnParam(t, connect(t, h, f.token(t, 0)), "effort"); !reflect.DeepEqual(got, param) {
		t.Errorf("the tool changed with the idea's level: %v, was %v", got, param)
	}
}

// spawn_agent offers the models as an enum, and list_agents shows the choice.
func TestSpawnModel(t *testing.T) {
	_, f, h, _ := setup(t)
	cs := connect(t, h, f.token(t, 0))
	if got := enum(spawnParam(t, cs, "model")); !slices.Equal(got, app.SubagentModels) {
		t.Errorf("model enum = %v", got)
	}
	if d, _ := spawnParam(t, cs, "model")["description"].(string); !strings.HasSuffix(d, "default opus") {
		t.Errorf("model description = %q", d)
	}
	if res := call(t, cs, "spawn_agent", map[string]any{"result_in": "new", "task": "t", "note": "p", "model": "nope"}, nil); !res.IsError {
		t.Error("spawn_agent with a model outside the enum succeeded")
	}
	var out spawnOutput
	call(t, cs, "spawn_agent", map[string]any{"result_in": "new", "task": "t", "note": "p", "model": "sonnet"}, &out)
	var listed listAgentsOutput
	call(t, cs, "list_agents", nil, &listed)
	models := map[string]string{}
	for _, ag := range listed.Agents {
		models[ag.Role] = ag.Model
	}
	if out.AgentID == "" || models["subagent"] != "sonnet" || models["control"] != "opus" {
		t.Errorf("agent %q, models %v", out.AgentID, models)
	}
}
