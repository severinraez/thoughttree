package web

import (
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestLastInput(t *testing.T) {
	if v := newLastInput(nil); v != nil {
		t.Errorf("a memo without inputs has the pill %+v", v)
	}
	busy := []agentChip{{}}
	notes := []replyLine{{Note: "Oak"}, {Here: true}, {Memo: memoRef{Title: "Roof"}}}
	for _, tt := range []struct {
		name, src  string
		reply      replyView
		text, want string // the pill's text, and its state and reply
	}{
		{"waiting", "make *it* wide\n\nand `long`", replyView{}, "make it wide and long", "waiting|"},
		{"quotes", "> Which?\n>\n> > or\n\nA\n\n> Click?\n\nscroll", replyView{}, "A · scroll", "waiting|"},
		{"only a quote", "> this", replyView{}, "this", "waiting|"},
		{"image", "![](/ideas/i1/images/x.png)", replyView{}, "Image", "waiting|"},
		{"working", "x", replyView{Working: busy, Lines: notes}, "x", "working|"},
		{"replied", "x", replyView{Lines: notes, Done: "answered"}, "x", "replied|Oak · Small edits to this memo · Small edits to “Roof”"},
		{"no change", "x", replyView{None: true}, "x", "no change|"},
		{"stopped", "x", replyView{Stopped: true, Lines: notes}, "x", "stopped|"},
	} {
		v := newLastInput([]inputView{{Text: "<p>earlier</p>"}, {Text: renderMarkdown(tt.src), Reply: tt.reply}})
		if v.Text != tt.text || v.State+"|"+v.Reply != tt.want {
			t.Errorf("%s: got %q, %q, want %q, %q", tt.name, v.Text, v.State+"|"+v.Reply, tt.text, tt.want)
		}
	}
	if got := newLastInput([]inputView{{Text: "a</blockquote>b"}}).Text; got != "a · b" {
		t.Errorf("a stray end of a quote: got %q", got)
	}
}

func TestLastInputOnPage(t *testing.T) {
	b := houseBackend()
	m := &b.memos["i1"][0]
	m.Inputs = []store.Input{{ID: "in0", Text: "first", Time: time.Now().Add(-2 * time.Hour)}, {ID: "in1", Text: "which <i>doors</i>?", Time: time.Now().Add(-time.Hour)}}
	b.activities = []store.Activity{{Time: time.Now(), MemoID: m.ID, Kind: store.ActivityUpdated, AgentID: "a1", Role: store.RoleControl,
		Inputs: []string{"in1"}, Notes: []store.ChangeNote{{Note: "Oak & <b>steel</b>"}}}}
	page := get(t, Handler(b), "/ideas/i1").Body.String()
	_, pill, ok := strings.Cut(page, `<div id="last-input-`+m.ID+`"`)
	pill, _, _ = strings.Cut(pill, "</div>")
	if !ok {
		t.Fatal("the memo has no place for the pill")
	}
	for _, want := range []string{"data-last-input", "doors", "Oak &amp; &lt;b&gt;steel&lt;/b&gt;"} {
		if !strings.Contains(pill, want) {
			t.Errorf("the pill has no %q:\n%s", want, pill)
		}
	}
}
