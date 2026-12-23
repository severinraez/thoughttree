package app

import (
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// MemoReport is what an agent says about a memo it creates or changes. The
// status and the questions are stored on the memo and shown above its
// content. The app passes the report on to the control agent when the
// subagent's turn ends, so that the control agent need not read the memo.
// A subagent must give a status and a summary; the control agent may give a
// status and questions, and its summary is ignored.
type MemoReport struct {
	Status    string   // one of store.MemoStatuses; empty keeps the memo's status
	Summary   string   // two or three sentences
	Questions []string // for the user, each Markdown without a number; nil keeps the memo's, an empty list clears them

	// What the change is for and about, which the user sees with their inputs.
	// Both roles give it, except for agent memos, where it is ignored.
	Inputs  []string // IDs of the user inputs the change is for
	Changes []Change // what changed; needed unless Minor
	Minor   bool     // a change that needs no note, such as fixing a typo
}

// Change is what an agent says about a change to a memo: which chapter it is
// about, by its heading (empty for the whole memo), and a few words.
type Change struct {
	Heading, Note string
}

// errNotWorking refuses a memo change from a subagent that is not in a turn,
// for example because it was cancelled while the call was on its way.
var errNotWorking = errors.New("you are not working on a task any more, so you cannot change memos")

// errAgentMemoReport refuses a status or questions on an agent memo.
var errAgentMemoReport = errors.New("this is an agent memo, which has no status and no questions: leave them out. Anything the user should read, decide or answer goes into a normal memo")

// checkReport checks the report that comes with a memo change by c. Only
// subagents must give one, and only for a normal memo: an agent memo
// (agentMemo) takes no status and no questions, and needs no summary.
func checkReport(c Caller, r MemoReport, agentMemo bool) error {
	if agentMemo {
		if r.Status != "" || len(cleanQuestions(r.Questions)) > 0 {
			return errAgentMemoReport
		}
		return nil
	}
	for _, q := range r.Questions {
		if n := numbered.FindString(q); n != "" {
			return fmt.Errorf("a question starts with the number %q: give each question as an entry of its own in questions, without a number. The app numbers them. Nothing was changed", strings.TrimSpace(n))
		}
	}
	if c.Role != store.RoleSubagent {
		if r.Status != "" && !slices.Contains(store.MemoStatuses, r.Status) {
			return fmt.Errorf("status %q is not one of: %s", r.Status, strings.Join(store.MemoStatuses, ", "))
		}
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

// numbered matches the number at the start of a question.
var numbered = regexp.MustCompile(`^\s*\d{1,9}[.)]\s`)

// cleanQuestions returns the questions without space around them and without
// empty ones. Of nil it returns nil, which keeps a memo's questions.
func cleanQuestions(questions []string) []string {
	if questions == nil {
		return nil
	}
	clean := []string{}
	for _, q := range questions {
		if q = strings.TrimSpace(q); q != "" {
			clean = append(clean, q)
		}
	}
	return clean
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
// when c's turn ends, and if a helper of c did it, for list_helper_changes.
// Only the latter learns of agent memos. Changes by the control agent are not
// noted.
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
		Title:            m.DisplayTitle(),
		Created:          created,
		LinkTo:           linkTo,
		Status:           r.Status,
		Summary:          strings.TrimSpace(r.Summary),
		QuestionsForUser: len(m.Questions) > 0,
	}
	a.recordHelperChangeLocked(ag, c.Helper, ch)
	if m.AgentMemo() {
		return
	}
	ag.rec.Changes = addChange(ag.rec.Changes, ch)
	a.saveLocked(ag)
}

// addChange returns changes with ch, which replaces an earlier change to the
// same memo.
func addChange(changes []store.MemoChange, ch store.MemoChange) []store.MemoChange {
	changes = slices.Clone(changes)
	if i := slices.IndexFunc(changes, func(old store.MemoChange) bool { return old.MemoID == ch.MemoID }); i >= 0 {
		ch.Created, ch.LinkTo = changes[i].Created, changes[i].LinkTo
		changes = slices.Delete(changes, i, i+1)
	}
	return append(changes, ch)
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
