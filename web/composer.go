package web

// editorView is what the template "editor" shows: the inside of a composer.
type editorView struct {
	Placeholder string

	// SendMenu is the ID of the menu next to the send button, which offers to
	// hand over first. Without it there is neither the menu nor the button.
	SendMenu string
	Handover string // what handing over first does here, as a tooltip

	// ButtonsBelow leaves the buttons out of the field. Whoever shows the
	// editor puts them below it, with the template "composer-buttons".
	ButtonsBelow bool
}
