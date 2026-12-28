package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// spawnRunnerSchema returns the runner parameter of spawn_agent as the
// session sees it, nil if there is none.
func spawnRunnerSchema(t *testing.T, cs *mcp.ClientSession) map[string]any {
	t.Helper()
	return spawnParam(t, cs, "runner")
}

// spawnParam returns the schema of a parameter of spawn_agent as the session
// sees it, nil if there is none.
func spawnParam(t *testing.T, cs *mcp.ClientSession, name string) map[string]any {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range res.Tools {
		if tl.Name != "spawn_agent" {
			continue
		}
		b, err := json.Marshal(tl.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			Properties map[string]map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		return s.Properties[name]
	}
	t.Fatal("no spawn_agent")
	return nil
}

func enum(p map[string]any) []string {
	var out []string
	for _, v := range p["enum"].([]any) {
		out = append(out, v.(string))
	}
	return out
}

// Without runners.json, spawn_agent has no runner parameter.
func TestSpawnWithoutRunners(t *testing.T) {
	_, f, h, _ := setup(t)
	cs := connect(t, h, f.token(t, 0))
	if p := spawnRunnerSchema(t, cs); p != nil {
		t.Errorf("runner parameter without runners.json: %v", p)
	}
}

// spawn_agent's runner enum lists the runners each idea allows, and follows
// changes with the next session.
func TestSpawnRunnerEnumPerIdea(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := runners.Parse([]byte(`{"runners": {"devvm": {"type": "ssh", "start": ["/bin/true"], "connect": ["ssh", "vm"]}}}`), "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeStarter{}
	a, err := app.New(app.Options{Store: st, Starter: f, MCPURL: "http://test/mcp", Runners: cfg})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	h := Handler(a)

	vm, err := st.CreateIdea("vm idea")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetIdeaRunners(vm.ID, []string{"host", "devvm"}, "devvm"); err != nil {
		t.Fatal(err)
	}
	if err := a.Input(vm.ID, "", "", "go", nil); err != nil {
		t.Fatal(err)
	}
	vmToken := f.token(t, 0)
	if _, err := a.StartIdea("host idea", nil); err != nil {
		t.Fatal(err)
	}
	hostToken := f.token(t, 1)

	p := spawnRunnerSchema(t, connect(t, h, vmToken))
	if got := enum(p); !slices.Equal(got, []string{"host", "devvm"}) {
		t.Errorf("vm idea: runner enum %v", got)
	}
	if got := enum(spawnRunnerSchema(t, connect(t, h, hostToken))); !slices.Equal(got, []string{"host"}) {
		t.Errorf("host idea: runner enum %v", got)
	}

	cs := connect(t, h, vmToken)
	var listed listAgentsOutput
	call(t, cs, "list_agents", nil, &listed)
	if len(listed.Agents) == 0 || listed.Agents[0].Runner != "host" {
		t.Errorf("list_agents: %+v", listed.Agents)
	}
	if res := call(t, cs, "spawn_agent", map[string]any{"result_in": "new", "task": "t", "note": "p", "runner": "nope"}, nil); !res.IsError {
		t.Error("spawn_agent on a runner outside the enum succeeded")
	}

	if err := a.SetIdeaRunners(vm.ID, []string{"devvm"}, "devvm"); err != nil {
		t.Fatal(err)
	}
	if got := enum(spawnRunnerSchema(t, connect(t, h, vmToken))); !slices.Equal(got, []string{"devvm"}) {
		t.Errorf("vm idea after the change: runner enum %v", got)
	}
}
