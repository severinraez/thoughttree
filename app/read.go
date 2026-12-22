package app

import (
	"log"

	"github.com/severinraez/thoughttree/store"
)

// Reads returns which agents opened which of the idea's memos, the oldest
// first.
func (a *App) Reads(ideaID string) ([]store.MemoRead, error) { return a.st.Reads(ideaID) }

// OpenMemo is GetMemo for an agent that asked for the memo (the get_memo
// tool): it also records that the agent, or its helper, has read it.
func (a *App) OpenMemo(c Caller, memoID string) (store.Memo, error) {
	m, err := a.GetMemo(c, memoID)
	if err != nil {
		return m, err
	}
	a.noteRead(a.asHelper(c), m.ID)
	return m, nil
}

// noteRead records that agent c opened a memo, and tells those who watch the
// agent if it is the first time. A failure is only logged: the agent can go on
// without the record.
func (a *App) noteRead(c Caller, memoID string) {
	added, err := a.st.AddRead(c.IdeaID, store.MemoRead{MemoID: memoID, AgentID: c.AgentID, Helper: c.Helper})
	if err != nil {
		log.Printf("app: note that agent %s read memo %s: %v", c.AgentID, memoID, err)
	}
	if added {
		a.transcripts.events.publish(source{c.IdeaID, c.AgentID, c.Helper}.topic())
	}
}
