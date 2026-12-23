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

	// TextWidth is the CSS width the text asks for beside the select and the
	// buttons. It gets more where there is room, and less only once the
	// select is as narrow as it gets.
	TextWidth string
}
