package mcpserver

import (
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/app"
)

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
	if res := call(t, cs, "spawn_agent", map[string]any{"task": "t", "note": "p", "model": "nope"}, nil); !res.IsError {
		t.Error("spawn_agent with a model outside the enum succeeded")
	}
	var out spawnOutput
	call(t, cs, "spawn_agent", map[string]any{"task": "t", "note": "p", "model": "sonnet"}, &out)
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
