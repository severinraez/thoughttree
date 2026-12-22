package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// checkedPrompt is the line added to the system prompt of a subagent whose
// tools are not approved in advance: claude's permission check, such as auto
// mode, may refuse its actions, and nobody is asked.
const checkedPrompt = "- A permission check looks at your actions before they run and may block one. Nobody is asked then, so the action stays blocked. Don't get the same thing done another way. Carry on with what doesn't depend on it, and if the task needs it, ask the user in your memo's questions, naming the exact action and why it was blocked."

// addBlocked notes an action of ag that claude's permission check refused, to
// show it on the agent and tell the control agent when the turn ends. The
// same action tried again counts once.
func (a *App) addBlocked(ag *agent, e agents.Event) {
	b := store.BlockedAction{Tool: e.Tool, Action: actionLine(e.Input), Reason: cut(oneLine(e.Text), 300)}
	a.mu.Lock()
	defer a.mu.Unlock()
	if slices.ContainsFunc(ag.rec.Blocked, func(o store.BlockedAction) bool { return o.Tool == b.Tool && o.Action == b.Action }) {
		return
	}
	ag.rec.Blocked = append(ag.rec.Blocked, b)
}

// actionLine returns what a tool call would have done, in one line: its
// command, file or address, or else its whole input.
func actionLine(input json.RawMessage) string {
	const limit = 500
	var args map[string]any
	if json.Unmarshal(input, &args) == nil {
		for _, name := range []string{"command", "file_path", "url", "query", "path", "pattern", "description", "skill"} {
			if s, ok := args[name].(string); ok && s != "" {
				return cut(oneLine(s), limit)
			}
		}
	}
	return cut(oneLine(string(input)), limit)
}

// cut shortens s to limit characters.
func cut(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + "…"
}

// describeBlocked tells the control agent about the actions that were blocked
// in a subagent's turn, starting with a line break; empty if there were none.
func describeBlocked(blocked []store.BlockedAction) string {
	if len(blocked) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nBlocked by claude's permission check, so not done:")
	for _, x := range blocked {
		fmt.Fprintf(&b, "\n- %s: %s", x.Tool, x.Action)
		if x.Reason != "" {
			fmt.Fprintf(&b, " (reason: %s)", x.Reason)
		}
	}
	b.WriteString("\nWhether to allow a blocked action is the user's decision. Do not approve it in a note, and do not have it done another way or on another runner. If the task still needs it and no memo asks the user yet, put the question into the memo concerned, naming the action. If the user allows it, pass on their input by its ID.")
	return b.String()
}
