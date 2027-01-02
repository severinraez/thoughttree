package web

import (
	"html/template"
	"strings"
)

// The pill with the last input of a memo, which shows left of the buttons to
// its ends while the input is out of view: the input's text and what became of
// it, on one line. live.ts shows, places and handles it.

const (
	lastInputLen  = 200 // characters of each text in the pill; the browser cuts it to the width
	lastInputTips = 600 // and in its tooltip
)

// The states of an input, as the pill shows them.
const (
	inputWaiting  = "waiting" // nobody has it yet, or it is from before replies were recorded
	inputWorking  = "working"
	inputReplied  = "replied"
	inputNoChange = "no change" // the agents finished without changing a memo
	inputStopped  = "stopped"
)

// lastInputView is the pill with the last input written on a memo.
type lastInputView struct {
	Text  string // without what it quotes
	State string
	Reply string // the notes of the agents, if it was replied to
	Title string // both in full, with the times
}

// newLastInput returns the pill for the last of a memo's inputs, nil if it has
// none. It needs the replies.
func newLastInput(ins []inputView) *lastInputView {
	if len(ins) == 0 {
		return nil
	}
	in := ins[len(ins)-1]
	full := textOf(in.Text)
	var answers []string // to each quote, if there are several
	for _, part := range outsideQuotes(in.Text) {
		if t := textOf(part); t != "" {
			answers = append(answers, t)
		}
	}
	text := strings.Join(answers, " · ")
	if text == "" {
		text = full // only a quote
	}
	if text == "" {
		text = "Image"
	}
	v := &lastInputView{Text: cut(text, lastInputLen), State: inputState(in.Reply)}
	title := "Your last input (" + in.Time + "): " + cut(text, lastInputTips)
	switch v.State {
	case inputReplied:
		reply := replyText(in.Reply.Lines)
		v.Reply = cut(reply, lastInputLen)
		title += "\n\nReply"
		if in.Reply.Time != "" {
			title += " (" + in.Reply.Time + ")"
		}
		title += ": " + cut(reply, lastInputTips)
	case inputWorking:
		title += "\n\nAn agent is working on it"
	case inputNoChange:
		title += "\n\nFinished, no memo changed"
	case inputStopped:
		title += "\n\nStopped before it finished"
	}
	v.Title = title + "\n\nClick to go to it"
	return v
}

// inputState returns the state of an input with the reply r. While an agent is
// at work it is not replied to yet, also if a memo has changed already.
func inputState(r replyView) string {
	switch {
	case len(r.Working) > 0:
		return inputWorking
	case r.Stopped:
		return inputStopped
	case r.None:
		return inputNoChange
	case len(r.Lines) > 0:
		return inputReplied
	}
	return inputWaiting
}

// replyText returns what the agents said about their changes, on one line.
func replyText(lines []replyLine) string {
	var notes []string
	for _, l := range lines {
		switch {
		case l.Note != "":
			notes = append(notes, l.Note)
		case l.Here:
			notes = append(notes, "Small edits to this memo")
		default:
			notes = append(notes, "Small edits to “"+l.Memo.Title+"”")
		}
	}
	return strings.Join(notes, " · ")
}

// outsideQuotes returns the parts of rendered Markdown between its
// blockquotes, which may be nested.
func outsideQuotes(h template.HTML) []template.HTML {
	const start, end = "<blockquote>", "</blockquote>"
	var parts []template.HTML
	s, depth := string(h), 0
	part := func(n int) {
		if depth == 0 {
			parts = append(parts, template.HTML(s[:n]))
		}
	}
	for {
		i, j := strings.Index(s, start), strings.Index(s, end)
		switch {
		case i >= 0 && (j < 0 || i < j):
			part(i)
			depth++
			s = s[i+len(start):]
		case j >= 0:
			part(j)
			depth = max(0, depth-1)
			s = s[j+len(end):]
		default:
			part(len(s))
			return parts
		}
	}
}
