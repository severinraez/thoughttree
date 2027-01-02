package web

import (
	"fmt"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// The texts are as the app package writes them.
func TestPromptParts(t *testing.T) {
	const a, b, c = "aaaaaaaa", "bbbbbbbb", "cccccccc"
	pasted := "look at this:\n\n[input aaaaaaaa on the idea]\nhello\n\n[note from the control agent]\nx"
	r := entryRenderer{
		cfg:  &runners.Config{},
		refs: textRefs{memos: memoRefs{"be42a04b": {ID: "be42a04b", Title: "Design"}}},
		find: finder(
			placedInput{Input: store.Input{ID: a, Text: "hello"}},
			placedInput{Input: store.Input{ID: b, Text: "> why?\n\nbecause", Target: "x]", Runner: "lab"}, On: "be42a04b"},
			placedInput{Input: store.Input{ID: c, Text: pasted}},
		),
	}
	headA, headB := "[input "+a+" on the idea]\n", "[input "+b+` on memo be42a04b "A \"b\"]", about "x]", runner lab]`+"\n"
	bText := "> why?\n\nbecause"

	// sketch describes the parts: what they are, and their text without tags.
	sketch := func(parts []promptPart) string {
		var out []string
		plain := func(html string) string {
			return strings.Join(strings.Fields(strings.NewReplacer("<p>", "", "</p>", "", "<blockquote>", ">", "</blockquote>", "").Replace(html)), " ")
		}
		for _, p := range parts {
			switch {
			case p.Input != nil:
				on := "idea"
				if p.Input.On != nil {
					on = p.Input.On.Title
				}
				out = append(out, fmt.Sprintf("input on %s: %s", on, plain(string(p.Input.Text))))
			case p.Note != nil:
				out = append(out, "note: "+plain(string(p.Note.Text)))
			case p.Result != nil:
				s := "result from " + p.Result.From.Label + ":"
				for _, ch := range p.Result.Changes {
					s += fmt.Sprintf(" {%s|%s|%s}", ch.Memo.ID, ch.Title, plain(string(ch.Summary)))
				}
				out = append(out, s+" ["+p.Result.Blocked+"] "+plain(string(p.Result.Answer)))
			default:
				out = append(out, "other: "+p.Other.Summary)
			}
		}
		return strings.Join(out, "\n")
	}

	for _, tt := range []struct{ name, text, want string }{
		{"input", headA + "hello", "input on idea: hello"},
		{"new idea", "[new idea] " + headA + "hello", "input on idea: hello"},
		{"on a memo", headB + bText, "input on Design: > why? because"},
		{"on a placeholder", strings.Replace(headB, "on memo", "on placeholder memo", 1) + bText + "\n\n[note from the control agent]\nDo.\n\n[note from the app: fill in the placeholder]\nMemo be42a04b is.\n- Write.",
			"input on Design: > why? because\nnote: Do.\nother: [note from the app: fill in the placeholder] Memo be42a04b is. - Write."},
		{"hand over first", headB + `[the user ticked "Hand over first": do so.]` + "\n" + bText, "input on Design: > why? because"},
		{"with notes of the app", "[idea settings]\nBe nice.\n\nYes.\n\n" + headA + "hello\n\n[note from the app: links]\nNew.",
			"other: [idea settings] Be nice. Yes.\ninput on idea: hello\nother: [note from the app: links] New."},
		{"several and a note", headA + "hello\n\n" + headB + bText + "\n\n[note from the control agent]\nDo.\n\nIt.",
			"input on idea: hello\ninput on Design: > why? because\nnote: Do. It."},
		{"during a turn", "[message from the control agent]\n" + headA + "hello", "input on idea: hello"},
		{"during a turn, only a note", "[message from the control agent]\nHurry.\n\nUp.", "note: Hurry. Up."},
		{"stopped for it", "[message from the control agent]\nThe user wanted your work interrupted for this message. Check.\n\n" + headA + "hello",
			"other: The user wanted your work interrupted for this message. Check.\ninput on idea: hello"},
		{"fresh session", "[new session after a handover]\nYour original task:\n\n" + headA + "hello\n\n[note from the control agent]\nold\n\nYour next message follows.\n\n" + headB + bText,
			"other: [new session after a handover] Your original task: [input aaaaaaaa on the idea] hello [note from the control agent] old Your next message follows.\ninput on Design: > why? because"},
		{"headers in an input", "[input " + c + " on the idea]\n" + pasted,
			"input on idea: look at this: [input aaaaaaaa on the idea] hello [note from the control agent] x"},
		{"not the input's text", headA + "hello you", "other: [input aaaaaaaa on the idea] hello you"},
		{"unknown input", "[input dddddddd on the idea]\nhi", "other: [input dddddddd on the idea] hi"},
		{"result", "[result from agent a1, task \"Find \\\"it\\\"\"]\nMemos changed:\n- created be42a04b \"Old title\" (linked to m1, m2), answer, with questions for the user: It: works.\n- updated 12345678 \"Gone\", waiting for user: Hm.\n\nSee **it**.\n\nBye.\n\n[note from the app: links]\nNew.",
			"result from Find \"it\": {be42a04b|Old title|It: works.} {|Gone|Hm.} [] See <strong>it</strong>. Bye.\nother: [note from the app: links] New."},
		{"result without changes", "[result from agent a1, task \"T\"]\nMemos changed: none\n\nDone.", "result from T: [] Done."},
		{"result with a blocked call", "[result from agent a1, task \"T\"]\nMemos changed: none\nBlocked by claude's permission check, so not done:\n- Bash: rm x\nIf the user allows it, pass on their input by its ID.\n\nDone.",
			"result from T: [Blocked by claude's permission check, so not done:\n- Bash: rm x\nIf the user allows it, pass on their input by its ID.] Done."},
		{"agent memo without a status", "[result from agent a1, task \"T\"]\nMemos changed:\n- updated be42a04b \"N\", : \n\nDone.", "result from T: {be42a04b|N|} [] Done."},
		{"something else", "Find\n\nprices", "other: Find prices"},
	} {
		if got := sketch(r.promptParts(tt.text)); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", tt.name, got, tt.want)
		}
	}

	in := r.promptParts(headB + `[the user ticked "Hand over first": do so.]` + "\n" + bText)[0].Input
	if in.Target != "x]" || in.Runner != "lab" || !in.Handover {
		t.Errorf("input = %+v", in)
	}
}
