package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// claude records a session's system prompt and tools at its start and keeps
// them when the session is resumed, whatever it is passed then (checked with
// 2.1.355). So after an update of the app that changes them, an agent would go
// on with the old ones. The app stores with each agent which ones it knows. If
// they are out of date when the agent gets its next message, a control agent
// first hands over to a fresh one, and a subagent is told what has changed. The
// same goes for the user's instructions for subagents.

// SetToolDocs sets where the app learns which tools of its own it gives to
// agents of a role. The MCP server, which has them, calls it before any agent
// runs. Without it, only system prompts are compared.
func (a *App) SetToolDocs(f func(role string) []store.ToolDoc) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.toolDocs = f
}

// instructionsLocked returns the instructions a session of ag gets if it
// starts now.
func (a *App) instructionsLocked(ag *agent) store.Instructions {
	in := store.Instructions{Prompt: ag.prompt, User: ag.user}
	if a.toolDocs != nil {
		in.Tools = a.toolDocs(ag.rec.Role)
	}
	return in
}

// staleLocked reports whether ag's session knows other instructions than the
// current ones. A session from before they were recorded counts as stale.
func (a *App) staleLocked(ag *agent) bool {
	return ag.hasSession() && ag.rec.Instructions != a.instructionsLocked(ag).ID()
}

// hasSession reports whether ag's next turn continues a session.
func (ag *agent) hasSession() bool { return ag.sess != nil || ag.rec.SessionID != "" }

// handOverIfStaleLocked has the control agent ag hand over before msg, the
// next message in its queue, if its instructions are out of date. It returns
// the message to work on now. A message it was cut off at comes first: a
// successor would not know what is done already.
func (a *App) handOverIfStaleLocked(ag *agent, msg store.Message) store.Message {
	if ag.rec.Role != store.RoleControl || ag.finishRequested || ownTurn(msg) || a.resetting[ag.rec.IdeaID] || !a.staleLocked(ag) {
		return msg
	}
	ag.finishRequested = true
	ag.rec.Queue = append([]store.Message{msg}, ag.rec.Queue...)
	handover := store.Message{Handover: true, FinishWork: true, Text: updateReason}
	if msg.Input {
		handover.HandoverFor = msg.Text
	}
	return handover
}

// giveInstructionsLocked notes the instructions that ag knows once the turn
// that starts now has given them to it, and returns what a subagent has to be
// told of them; "" if nothing.
func (a *App) giveInstructionsLocked(ag *agent) string {
	in := a.instructionsLocked(ag)
	id := in.ID()
	ag.giving = ""
	if ag.hasSession() && ag.rec.Role == store.RoleControl {
		return "" // it hands over instead
	}
	if ag.hasSession() && ag.rec.Instructions == id {
		return ""
	}
	if _, err := a.st.SaveInstructions(ag.rec.IdeaID, in); err != nil {
		// Then it is told everything after the next update.
		log.Printf("app: agent %s: %v", ag.rec.ID, err)
	}
	ag.giving = id
	if !ag.hasSession() {
		return ""
	}
	var old *store.Instructions
	if ag.rec.Instructions != "" {
		o, err := a.st.Instructions(ag.rec.IdeaID, ag.rec.Instructions)
		if err != nil {
			log.Printf("app: agent %s: %v", ag.rec.ID, err)
		} else {
			old = &o
		}
	}
	return updateNote(old, in)
}

// gaveInstructions notes that ag got the instructions of its running turn. The
// caller saves ag.
func (ag *agent) gaveInstructions() {
	if ag.giving != "" {
		ag.rec.Instructions, ag.giving = ag.giving, ""
	}
}

// userNote ends updateNote if the user's instructions changed: it gives them in
// full, since a changed line may say little without the ones around it.
func userNote(now string) string {
	if now == "" {
		return "The user removed their instructions for subagents. Those in your system prompt or in an earlier note no longer count."
	}
	return "The user changed their instructions for subagents. These replace the ones you had, if any:\n\n" + now
}

// updateNote tells a subagent how its instructions and tools differ from the
// old ones, which its session shows it. If old is nil, they are not known, and
// it gets the current ones in full.
func updateNote(old *store.Instructions, now store.Instructions) string {
	var b strings.Builder
	if old != nil && old.User != now.User {
		was, is := *old, now
		was.User, is.User = "", ""
		if was.ID() == is.ID() {
			return "[note from the app: your instructions have changed]\n" + userNote(now.User)
		}
	}
	b.WriteString("[note from the app: your instructions have changed]\nThe app was updated since you got your instructions, but your session keeps showing you the old ones. Where they differ, this note counts, not your system prompt or your tool descriptions. Tool calls are checked against the new fields.")
	if old == nil {
		b.WriteString(" What you were told at the start is not known any more, so here is everything.")
		old = &store.Instructions{}
	}
	added, gone := diffLines(old.Prompt, now.Prompt)
	if len(added) > 0 {
		b.WriteString("\n\nInstructions that are new or changed, in full:\n\n" + strings.Join(added, "\n"))
	}
	if len(gone) > 0 {
		b.WriteString("\n\nInstructions that no longer count as you have them, because they were changed (see above) or removed. Each is cut to its start:\n")
		for _, l := range gone {
			b.WriteString("\n> " + cut(strings.TrimSpace(l), 160))
		}
	}
	if tools := diffTools(old.Tools, now.Tools); tools != "" {
		b.WriteString("\n\nTools of thoughttree that are new or changed:\n" + tools)
	}
	if old.User != now.User {
		b.WriteString("\n\n" + userNote(now.User))
	}
	return b.String()
}

// diffLines returns the lines of now that are not in old, and the other way
// around. Each instruction is one line.
func diffLines(old, now string) (added, gone []string) {
	o, n := strings.Split(old, "\n"), strings.Split(now, "\n")
	missing := func(from, in []string) []string {
		var out []string
		for _, l := range from {
			if strings.TrimSpace(l) != "" && !slices.Contains(in, l) {
				out = append(out, l)
			}
		}
		return out
	}
	return missing(n, o), missing(o, n)
}

// diffTools describes how the tools differ, as a list; "" if they do not.
func diffTools(old, now []store.ToolDoc) string {
	var b strings.Builder
	find := func(ts []store.ToolDoc, name string) (store.ToolDoc, bool) {
		i := slices.IndexFunc(ts, func(t store.ToolDoc) bool { return t.Name == name })
		if i < 0 {
			return store.ToolDoc{}, false
		}
		return ts[i], true
	}
	for _, t := range now {
		o, known := find(old, t.Name)
		var lines []string
		if o.Description != t.Description {
			lines = append(lines, "description: "+t.Description)
		}
		lines = append(lines, diffFields(o.Input, t.Input)...)
		if known && len(lines) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n- %s", t.Name)
		for _, l := range lines {
			b.WriteString("\n  - " + l)
		}
	}
	for _, o := range old {
		if _, ok := find(now, o.Name); !ok {
			fmt.Fprintf(&b, "\n- %s: removed", o.Name)
		}
	}
	return b.String()
}

// diffFields describes how the fields of a tool's input differ, one line each.
func diffFields(old, now json.RawMessage) []string {
	type schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	var o, n schema
	// The store indents JSON, so compare it without white space.
	_ = json.Unmarshal(compact(old), &o) // without a schema there are no fields
	_ = json.Unmarshal(compact(now), &n)
	need := func(s schema, name string) string {
		if slices.Contains(s.Required, name) {
			return "required"
		}
		return "optional"
	}
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(n.Properties)) {
		if was, ok := o.Properties[name]; ok && string(was) == string(n.Properties[name]) && need(o, name) == need(n, name) {
			continue
		}
		lines = append(lines, fmt.Sprintf("field %s, %s: %s", name, need(n, name), n.Properties[name]))
	}
	for _, name := range slices.Sorted(maps.Keys(o.Properties)) {
		if _, ok := n.Properties[name]; !ok {
			lines = append(lines, fmt.Sprintf("field %s: removed", name))
		}
	}
	return lines
}

// compact returns JSON without white space, or nothing if it is not valid.
func compact(raw json.RawMessage) []byte {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return nil
	}
	return b.Bytes()
}
