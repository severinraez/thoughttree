package app

import (
	"log"

	"github.com/severinraez/thoughttree/store"
)

// Activities returns what agents did to the idea's memos, the oldest first.
func (a *App) Activities(ideaID string) ([]store.Activity, error) { return a.st.Activities(ideaID) }

// noteActivity records that agent c did something of the kind to memo m. r is
// c's report, empty for the control agent. A failure is only logged: the memo
// is stored, and an agent told otherwise would try again.
func (a *App) noteActivity(c Caller, m store.Memo, kind string, r MemoReport) {
	act := store.Activity{
		MemoID: m.ID, Version: m.Version, Kind: kind, AgentID: c.AgentID, Role: c.Role,
		Status: r.Status, Questions: r.QuestionsForUser,
	}
	if c.Role != store.RoleSubagent {
		act.Status, act.Questions = "", false
	}
	if err := a.st.AppendActivity(c.IdeaID, act); err != nil {
		log.Printf("app: note activity on memo %s: %v", m.ID, err)
	}
}
