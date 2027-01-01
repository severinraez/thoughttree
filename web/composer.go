package web

// editorView is what the template "editor" shows: the inside of a composer.
type editorView struct {
	Placeholder string

	// SendMenu is the ID of the menu next to the send button, which offers to
	// hand over first. Without it there is no menu, and the button only with
	// Send.
	SendMenu string
	Send     bool
	Handover string // what handing over first does here, as a tooltip
	// Replies are the quick replies in that menu; nil where there are none to
	// offer, as they are about a memo.
	Replies *quickReplies

	// Runner is the runner select in the field; nil on the new-idea page.
	Runner *runnerSelect

	// Stacked puts the select and the buttons below the text. Otherwise they
	// stand beside it until the user writes.
	Stacked bool

	// TextWidth is the CSS width the text asks for beside the select and the
	// buttons. It gets more where there is room, and less only once the
	// select is as narrow as it gets.
	TextWidth string
}

// quickReplies are the texts the user can send on a memo with a click.
type quickReplies struct {
	ID    string // of the element that holds them, which is live
	Texts []string
}
