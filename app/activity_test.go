package app

import (
	"reflect"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// Agents' creations, real updates and archiving are recorded with who did
// them and what a subagent reported. Updates that change nothing and the
// user's archiving are not.
func TestActivities(t *testing.T) {
	a, f := newApp(t, Options{})
	c, sub, sc := startSubagent(t, a, f)
	defer sub.answer("done")

	root, err := a.CreateMemo(c, "Root", "question", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	answer, err := a.CreateMemo(sc, "Answer", "draft", []string{root.ID}, MemoReport{Minor: true, Status: store.MemoOptions, Summary: "s"})
	if err != nil {
		t.Fatal(err)
	}
	createdAt := answer.Version // raised by the link
	same, text, q := "draft", "final", []string{"Which one?"}
	answer, err = a.UpdateMemo(sc, answer.ID, answer.Version, nil, &same, MemoReport{Minor: true, Status: store.MemoOptions, Summary: "s"})
	if err != nil {
		t.Fatal(err)
	}
	answer, err = a.UpdateMemo(sc, answer.ID, answer.Version, nil, &text, MemoReport{Minor: true, Status: store.MemoWaitingForUser, Summary: "s", Questions: q})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.ArchiveMemos(c, []string{root.ID}); err != nil {
		t.Fatal(err)
	}
	mine, _ := a.CreateMemo(c, "Mine", "", nil, MemoReport{Minor: true})
	if err := a.ArchiveMemo(c.IdeaID, mine.ID); err != nil {
		t.Fatal(err)
	}
	root = mustMemo(t, a, root.ID)

	got, err := a.Activities(c.IdeaID)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.Activity{
		{MemoID: root.ID, Version: 1, Kind: store.ActivityCreated, AgentID: c.AgentID, Role: store.RoleControl},
		{MemoID: answer.ID, Version: createdAt, Kind: store.ActivityCreated, AgentID: sc.AgentID, Role: store.RoleSubagent, Status: store.MemoOptions},
		{MemoID: answer.ID, Version: answer.Version, Kind: store.ActivityUpdated, AgentID: sc.AgentID, Role: store.RoleSubagent, Status: store.MemoWaitingForUser, Questions: true},
		{MemoID: root.ID, Version: root.Version, Kind: store.ActivityArchived, AgentID: c.AgentID, Role: store.RoleControl},
		{MemoID: mine.ID, Version: 1, Kind: store.ActivityCreated, AgentID: c.AgentID, Role: store.RoleControl},
	}
	rec, err := a.st.Agent(c.IdeaID, sc.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	for i := range want {
		if want[i].Role == store.RoleSubagent { // kept for when its record is gone
			want[i].Task, want[i].Runner = rec.Task, store.HostRunner
		}
	}
	if len(got) != len(want) {
		t.Fatalf("got %d activities, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		got[i].Time, got[i].Turn = want[i].Time, want[i].Turn
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("activity %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
