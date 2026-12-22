package mcpserver

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/store"
)

// A call that does not fit the fields is answered with them.
func TestInvalidArgumentsShowFields(t *testing.T) {
	_, f, h, _ := setup(t)
	cs := connect(t, h, f.token(t, 0))
	res := call(t, cs, "create_memo", map[string]any{"title": "Parts", "content": "x"}, nil)
	if !res.IsError {
		t.Fatal("no error")
	}
	var all string
	for _, c := range res.Content {
		b, _ := c.MarshalJSON()
		all += string(b)
	}
	for _, s := range []string{"input_ids", "may be out of date", "what changed there, in a few words"} {
		if !strings.Contains(all, s) {
			t.Errorf("error lacks %q: %s", s, all)
		}
	}
	// An error of the tool itself stays as it is.
	if res := call(t, cs, "get_memo", map[string]any{"memo_id": "00000000"}, nil); !res.IsError || len(res.Content) != 1 {
		t.Errorf("get_memo = %s", text(res))
	}
}

// The recorded tools are those the agents are served.
func TestToolDocs(t *testing.T) {
	a, f, h, _ := setup(t)
	want := toolNames(t, connect(t, h, f.token(t, 0)))
	var got []string
	for _, d := range controlDocs(a) {
		got = append(got, d.Name)
		if d.Description == "" || len(d.Input) == 0 {
			t.Errorf("tool %s = %+v", d.Name, d)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("tools = %v, want %v", got, want)
	}
	x := store.Instructions{Tools: controlDocs(a)}.ID()
	if y := (store.Instructions{Tools: controlDocs(a)}).ID(); x != y {
		t.Error("the fingerprint is not stable")
	}
}

func TestAddDoing(t *testing.T) {
	now := time.Now()
	var info agentInfo
	addDoing(&info, app.Doing{TurnStarted: now.Add(-12*time.Minute - 30*time.Second), LastActivity: now.Add(-250 * time.Second),
		Running: []app.RunningCall{{Tool: "Bash", Action: "go test", Since: now.Add(-250 * time.Second)}}}, now)
	if info.TurnFor != "12m30s" || info.LastActivity != "4m10s" || len(info.Running) != 1 || info.Running[0].For != "4m10s" {
		t.Errorf("info = %+v", info)
	}
}
