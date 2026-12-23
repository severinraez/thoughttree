package app

import (
	"fmt"
	"slices"
)

// QuickReplies returns the texts the user can send on a memo with a click.
func (a *App) QuickReplies() ([]string, error) { return a.st.QuickReplies() }

// SetQuickReplies sets the quick replies of all ideas, for the user. Each is
// plain text on one line; empty ones and repetitions are left out.
func (a *App) SetQuickReplies(replies []string) error {
	var clean []string
	for _, r := range replies {
		if r = oneLine(r); r != "" && !slices.Contains(clean, r) {
			clean = append(clean, r)
		}
	}
	changed, err := a.st.SetQuickReplies(clean)
	if err != nil {
		return fmt.Errorf("app: set quick replies: %w", err)
	}
	if changed {
		a.events.publishAll() // the memos of all ideas offer them
	}
	return nil
}
