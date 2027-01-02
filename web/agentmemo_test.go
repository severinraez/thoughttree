package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// An agent memo is drawn as a compact card: header only, no composer, with
// its users, and its links in blue.
func TestAgentMemoCard(t *testing.T) {
	b := houseBackend()
	b.memos["i1"] = append(b.memos["i1"], store.Memo{
		ID: "h1", Title: "Balcony", Kind: store.KindHandover, Version: 3, Content: "## Goal\n\nA balcony.",
		Links: []store.Link{{ID: "m2"}}, Updated: time.Now().Add(-5 * time.Minute),
	})
	b.memos["i1"][1].Links = append(b.memos["i1"][1].Links, store.Link{ID: "h1"})
	b.layouts["i1"]["h1"] = store.Frame{X: 400, Y: 448, W: 320, H: 44}
	a3 := &b.agents["i1"][2]
	a3.AgentMemos = []string{"h1"}
	a3.Current = &store.Message{Handover: true}
	body := get(t, Handler(b), "/ideas/i1").Body.String()

	start := strings.Index(body, `<article id="h1"`)
	if start < 0 {
		t.Fatal("no card for the agent memo")
	}
	card := body[start : start+strings.Index(body[start:], "</article>")]
	for _, want := range []string{`data-agent-memo="handover"`, "bg-blue-50", "Handover: Balcony", "Research balcony alternatives is editing",
		"used by Research balcony alternatives", "A balcony.", "--h: 44"} {
		if !strings.Contains(card, want) {
			t.Errorf("card lacks %q:\n%s", want, card)
		}
	}
	for _, unwanted := range []string{"data-composer", "data-grip", "data-see"} {
		if strings.Contains(card, unwanted) {
			t.Errorf("card has %q", unwanted)
		}
	}
	if !strings.Contains(body, `data-from="m2" data-to="h1" d=`) || !strings.Contains(body, `class="link" data-agent`) {
		t.Error("the link to the agent memo is not blue")
	}
}

func TestHandOverAndInputAfterHandover(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	if w := post(t, h, "/ideas/i1/agents/a3/handover", nil); w.Code != http.StatusSeeOther || len(b.handovers) != 1 || b.handovers[0] != "i1/a3" {
		t.Errorf("handover: %d, %q", w.Code, b.handovers)
	}
	if w := post(t, h, "/ideas/i1/inputs", url.Values{"text": {"roof"}, "handover": {"1"}}); w.Code != http.StatusNoContent {
		t.Errorf("input: %d %s", w.Code, w.Body)
	}
	if w := post(t, h, "/ideas/i1/inputs", url.Values{"text": {"tiles"}, "memo": {"m1"}, "handover": {"1"}}); w.Code != http.StatusNoContent {
		t.Errorf("input on a memo: %d %s", w.Code, w.Body)
	}
	if len(b.inputs) != 2 || b.inputs[0] != "i1//handover/roof" || b.inputs[1] != "i1/m1/handover/tiles" {
		t.Errorf("inputs = %q", b.inputs)
	}
}
