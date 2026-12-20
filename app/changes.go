package app

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// MemoReport is what a subagent says about a memo it creates or updates. The
// app passes it on to the control agent when the subagent's turn ends, so that
// the control agent need not read the memo. The control agent's own changes
// need none.
type MemoReport struct {
	Status           string // one of store.MemoStatuses
	Summary          string // two or three sentences
	QuestionsForUser bool   // the memo has questions the user has to answer
}

// errNotWorking refuses a memo change from a subagent that is not in a turn,
// for example because it was cancelled while the call was on its way.
var errNotWorking = errors.New("you are not working on a task any more, so you cannot change memos")

// checkReport checks the report that comes with a memo change by c. Only
// subagents must give one.
func checkReport(c Caller, r MemoReport) error {
	if c.Role != store.RoleSubagent {
		return nil
	}
	if !slices.Contains(store.MemoStatuses, r.Status) {
		return fmt.Errorf("status %q is not one of: %s", r.Status, strings.Join(store.MemoStatuses, ", "))
	}
	if strings.TrimSpace(r.Summary) == "" {
		return errors.New("summary is empty: say in two or three sentences what the memo now says")
	}
	return nil
}

// checkWriter refuses memo changes from a subagent that is not in a turn.
func (a *App) checkWriter(c Caller) error {
	if c.Role != store.RoleSubagent {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, c.AgentID)
	if err != nil {
		return err
	}
	if ag.rec.Current == nil || ag.cancelled {
		return errNotWorking
	}
	return nil
}

// recordChange notes that subagent c changed memo m, to tell the control agent
// when c's turn ends. Changes by the control agent are not noted.
func (a *App) recordChange(c Caller, m store.Memo, created bool, linkTo []string, r MemoReport) {
	if c.Role != store.RoleSubagent {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, c.AgentID)
	if err != nil {
		log.Printf("app: record memo change by agent %s: %v", c.AgentID, err)
		return
	}
	ch := store.MemoChange{
		MemoID:           m.ID,
		Title:            m.Title,
		Created:          created,
		LinkTo:           linkTo,
		Status:           r.Status,
		Summary:          strings.TrimSpace(r.Summary),
		QuestionsForUser: r.QuestionsForUser,
	}
	changes := ag.rec.Changes
	if i := slices.IndexFunc(changes, func(old store.MemoChange) bool { return old.MemoID == m.ID }); i >= 0 {
		ch.Created, ch.LinkTo = changes[i].Created, changes[i].LinkTo
		changes = slices.Delete(slices.Clone(changes), i, i+1)
	}
	ag.rec.Changes = append(changes, ch)
	a.saveLocked(ag)
}

// takeChangesLocked returns the memo changes ag has not reported yet and
// forgets them. The caller saves ag.
func takeChangesLocked(ag *agent) []store.MemoChange {
	changes := ag.rec.Changes
	ag.rec.Changes = nil
	return changes
}

// DescribeChanges describes memo changes to the control agent, one line per
// memo, or says that there were none.
func DescribeChanges(changes []store.MemoChange) string {
	if len(changes) == 0 {
		return "Memos changed: none"
	}
	var b strings.Builder
	b.WriteString("Memos changed:")
	for _, ch := range changes {
		verb := "updated"
		if ch.Created {
			verb = "created"
		}
		fmt.Fprintf(&b, "\n- %s %s %q", verb, ch.MemoID, ch.Title)
		if len(ch.LinkTo) > 0 {
			fmt.Fprintf(&b, " (linked to %s)", strings.Join(ch.LinkTo, ", "))
		}
		fmt.Fprintf(&b, ", %s", ch.Status)
		if ch.QuestionsForUser {
			b.WriteString(", with questions for the user")
		}
		fmt.Fprintf(&b, ": %s", oneLine(ch.Summary))
	}
	return b.String()
}

// oneLine joins the lines of s, so that a summary keeps to its list item.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
