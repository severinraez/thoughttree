package app

import (
	"log"

	"github.com/severinraez/thoughttree/store"
)

// Activities returns what agents did to the idea's memos, the oldest first.
func (a *App) Activities(ideaID string) ([]store.Activity, error) { return a.st.Activities(ideaID) }

// noteActivity records that agent c did something of the kind to memo m,
// as it is after the change, with the status and questions it has then. A
// failure is only logged: the memo is stored, and an agent told otherwise
// would try again. what says what the change is for and about (see
// checkChange).
func (a *App) noteActivity(c Caller, m store.Memo, kind string, what store.Activity) {
	act := store.Activity{
		MemoID: m.ID, Version: m.Version, Kind: kind, AgentID: c.AgentID, Role: c.Role, Helper: c.Helper, HelperTask: c.HelperTask,
		Status: m.Status, Questions: m.Questions != "",
		Inputs: what.Inputs, Notes: what.Notes, Turn: what.Turn,
	}
	if err := a.st.AppendActivity(c.IdeaID, act); err != nil {
		log.Printf("app: note activity on memo %s: %v", m.ID, err)
	}
}
