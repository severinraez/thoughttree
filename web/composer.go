package web

// editorView is what the template "editor" shows: the inside of a composer.
type editorView struct {
	Placeholder string

	// SendMenu is the ID of the menu next to the send button, which offers to
	// hand over first. Without it there is neither the menu nor the button.
	SendMenu string
	Handover string // what handing over first does here, as a tooltip

	// Runner is the runner select in the field; nil on the new-idea page.
	Runner *runnerSelect

	// Stacked puts the select and the buttons in a row below the text, so
	// that the text gets the full width, rather than beside it.
	Stacked bool
}
