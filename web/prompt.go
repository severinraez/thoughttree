package web

import (
	"html/template"
	"regexp"
	"strconv"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// The app writes what it sends to agents as one text, in which headers in
// square brackets say what comes next (app/inputs.go, app/midturn.go and
// endTurnLocked in app/app.go). promptParts takes such a text apart again, so
// that the transcript can show the user's inputs, the control agent's notes and
// the agents' results as cards. It only trusts a header of an input if the
// input's own text follows it: people paste such headers into their inputs.
// What it does not know stays text.

// promptPart is a part of a message to an agent. Exactly one of its fields is
// set.
type promptPart struct {
	Input  *promptInput
	Note   *promptNote
	Result *promptResult
	Other  *promptOther
}

// promptInput is a user input in a message.
type promptInput struct {
	On       *memoRef // nil for the idea
	Target   string
	Text     template.HTML
	Runner   string // the runner the user chose for it, if any
	Handover bool   // sent with "Hand over first"
}

// promptNote is the control agent's own text.
type promptNote struct {
	From agentChip
	Text template.HTML
}

// promptResult is what the control agent is told when an agent is done.
type promptResult struct {
	From    agentChip
	Changes []promptChange
	Blocked string        // what claude's permission check blocked, as text
	Answer  template.HTML // the agent's own words
}

// Long reports whether a card with the changes leaves something out.
func (r promptResult) Long() bool { return r.Blocked != "" || r.Answer != "" }

// promptChange is a memo that the agent created or updated.
type promptChange struct {
	Memo    memoRef // its ID is empty if the memo is gone
	Title   string
	Summary template.HTML
}

// promptOther is any other text, for example a handover instruction.
type promptOther struct{ Summary, Text string }

const (
	noteHead    = "[note from the control agent]\n"
	messageHead = "[message from the control agent]\n"
	appNote     = "\n\n[note from the app" // the app adds these at the end
	// sessionStartEnd ends what a fresh session of a subagent begins with.
	sessionStartEnd = "\n\nYour next message follows.\n\n"
	noChanges       = "Memos changed: none"
	changesHead     = "Memos changed:\n"
	blockedHead     = "Blocked by claude's permission check"
	blockedEnd      = "pass on their input by its ID."
)

const quoted = `("(?:[^"\\]|\\.)*")` // as written by %q

var (
	inputHead  = regexp.MustCompile(`^(?:\[new idea\] )?\[input ([0-9a-f]{8}) on (?:the idea|(?:placeholder )?memo )[^\n]*\]\n`)
	handover   = regexp.MustCompile(`^\[the user ticked "Hand over first"[^\n]*\]\n`)
	resultHead = regexp.MustCompile(`^\[result from agent ([^,\s]+), task ` + quoted + `\]\n`)
	changeLine = regexp.MustCompile(`^- (?:created|updated) ([0-9a-f]{8}) ` + quoted + `(?: \(linked to [^)]*\))?, [^:]*: ?(.*)$`)
)

// promptParts takes a message to an agent apart.
func (r entryRenderer) promptParts(text string) []promptPart {
	var parts []promptPart
	other := func(s string) {
		if s = strings.Trim(newlines.Replace(s), "\n"); strings.TrimSpace(s) != "" {
			parts = append(parts, promptPart{Other: &promptOther{Summary: oneLine(s), Text: s}})
		}
	}
	rest := text
	if i := strings.LastIndex(rest, sessionStartEnd); i >= 0 {
		// It may repeat the agent's first message, which is no news.
		other(rest[:i+len(sessionStartEnd)])
		rest = rest[i+len(sessionStartEnd):]
	}
	control := false // the rest is from the control agent, but for the inputs
	skipped := ""    // what is not known, up to rest
	flush := func() { other(skipped); skipped = "" }
	for rest != "" {
		if in, n := r.promptInput(rest); in != nil {
			flush()
			parts = append(parts, promptPart{Input: in})
			rest = strings.TrimLeft(rest[n:], "\n")
			continue
		}
		if after, ok := strings.CutPrefix(rest, messageHead); ok {
			flush()
			control, rest = true, after
			if strings.HasPrefix(rest, "The user wanted your work interrupted for this message.") {
				stopped, after, _ := strings.Cut(rest, "\n\n")
				other(stopped)
				rest = after
			}
			continue
		}
		after, isNote := strings.CutPrefix(rest, noteHead)
		if isNote || control && !strings.HasPrefix(rest, appNote[2:]) {
			flush()
			note, tail := cutAppNotes(after)
			parts = append(parts, promptPart{Note: &promptNote{From: r.controlChip(), Text: renderMarkdownRefs(note, r.refs)}})
			control, rest = false, tail
			continue
		}
		if m := resultHead.FindStringSubmatch(rest); m != nil {
			flush()
			body, tail := cutAppNotes(rest[len(m[0]):])
			parts = append(parts, promptPart{Result: r.promptResult(m[1], unquote(m[2]), body)})
			rest = tail
			continue
		}
		// On to the next paragraph.
		i := strings.Index(rest, "\n\n")
		if i < 0 {
			i = len(rest)
		} else {
			i += 2
		}
		skipped, rest = skipped+rest[:i], rest[i:]
	}
	flush()
	return parts
}

// promptInput returns the user input that s starts with, header included, and
// its length in s; nil if s starts with something else.
func (r entryRenderer) promptInput(s string) (*promptInput, int) {
	m := inputHead.FindStringSubmatch(s)
	if m == nil || r.find == nil {
		return nil, 0
	}
	in, ok := r.find(m[1])
	if !ok {
		return nil, 0
	}
	n := len(m[0])
	hand := handover.FindString(s[n:])
	if !strings.HasPrefix(s[n+len(hand):], in.Text) {
		return nil, 0
	}
	n += len(hand) + len(in.Text)
	if tail := s[n:]; tail != "" && !strings.HasPrefix(tail, "\n\n") {
		return nil, 0
	}
	v := &promptInput{Target: in.Target, Text: renderMarkdownRefs(in.Text, r.refs), Runner: in.Runner, Handover: hand != ""}
	if in.On != "" {
		ref := r.refs.memos[in.On]
		v.On = &ref
	}
	return v, n
}

// promptResult reads what the app reports of an agent's turn after the header:
// the memos it changed, what was blocked, and its answer.
func (r entryRenderer) promptResult(agentID, task, body string) *promptResult {
	v := &promptResult{From: r.chip(agentID, task)}
	if after, ok := strings.CutPrefix(body, noChanges); ok {
		body = after
	} else if after, ok := strings.CutPrefix(body, changesHead); ok {
		for after != "" {
			line, next, _ := strings.Cut(after, "\n")
			m := changeLine.FindStringSubmatch(line)
			if m == nil {
				break
			}
			v.Changes = append(v.Changes, promptChange{Memo: r.refs.memos[m[1]], Title: unquote(m[2]), Summary: renderMarkdownRefs(m[3], r.refs)})
			after = next
		}
		body = after
	}
	body = strings.TrimLeft(body, "\n")
	if strings.HasPrefix(body, blockedHead) {
		i := strings.Index(body, blockedEnd)
		if i < 0 {
			i = len(body)
		} else {
			i += len(blockedEnd)
		}
		v.Blocked, body = newlines.Replace(body[:i]), body[i:]
	}
	if body = strings.TrimSpace(body); body != "" {
		v.Answer = renderMarkdownRefs(body, r.refs)
	}
	return v
}

// cutAppNotes splits s before the notes that the app added at its end.
func cutAppNotes(s string) (before, notes string) {
	if i := strings.Index(s, appNote); i >= 0 {
		return s[:i], s[i+2:]
	}
	return s, ""
}

// chip names an agent. The transcript is not updated when the agent is done, so
// the chip does not say whether it is working.
func (r entryRenderer) chip(agentID, task string) agentChip {
	by := map[string]store.AgentRecord{}
	if r.agents != nil {
		for _, a := range r.agents() {
			by[a.ID] = a
		}
	}
	c := chipOf(run{agentID: agentID, role: store.RoleSubagent, task: task}, by, r.cfg)
	c.Running = false
	return c
}

// controlChip names the idea's control agent.
func (r entryRenderer) controlChip() agentChip {
	c := agentChip{Control: true, Label: "Control agent"}
	if r.agents != nil {
		for _, a := range r.agents() { // the last one is the current one
			if a.Role == store.RoleControl {
				c.ID, c.Known = a.ID, true
			}
		}
	}
	return c
}

// unquote undoes %q; what it can't read stays as it is.
func unquote(s string) string {
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s
}
