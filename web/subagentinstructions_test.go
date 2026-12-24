package web

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// cardViews returns what the cards of instructions for subagents show in a
// page, without their forms and the button to add one.
func cardViews(t *testing.T, h http.Handler) []string {
	t.Helper()
	page := get(t, h, "/ideas/i1").Body.String()
	return regexp.MustCompile(`(?s)<div data-card="[^"]+".*?<template data-card-form>`).FindAllString(page, -1)
}

func TestSubagentInstructionCards(t *testing.T) {
	b := runnersBackend(t)
	b.ideas[0].SubagentInstructions = []store.SubagentInstructions{
		{ID: "c1", Runners: []string{"devvm", "gone"}, Text: "Run the **tests**."},
		{ID: "c2", All: true, Text: "Keep memos short."},
	}
	h := Handler(b)
	cards := cardViews(t, h)
	if len(cards) != 2 {
		t.Fatalf("%d cards, want 2", len(cards))
	}
	if !strings.Contains(cards[0], "Keep memos short.") || !strings.Contains(cards[0], "All runners") || strings.Contains(cards[0], "devvm") {
		t.Errorf("the card for all runners is not first, or names others:\n%s", cards[0])
	}
	for _, want := range []string{"<strong>tests</strong>", ">devvm<", ">gone<", "No longer in runners.json"} {
		if !strings.Contains(cards[1], want) {
			t.Errorf("the second card lacks %q:\n%s", want, cards[1])
		}
	}
	if strings.Contains(cards[1], ">lab<") {
		t.Error("the second card shows a runner it is not for")
	}

	// With only host there is nothing to choose.
	b = houseBackend()
	b.ideas[0].SubagentInstructions = []store.SubagentInstructions{{ID: "c2", All: true, Text: "Keep memos short."}}
	page := get(t, Handler(b), "/ideas/i1").Body.String()
	if strings.Contains(page, "All runners") || !strings.Contains(page, `<input type="hidden" name="all" value="1">`) {
		t.Error("the cards offer runners with only host configured")
	}
}

func TestSetSubagentInstructions(t *testing.T) {
	b := runnersBackend(t)
	h := Handler(b)
	const path = "/ideas/i1/settings/subagent-instructions"
	send := func(path string, form url.Values, status int) string {
		t.Helper()
		w := post(t, h, path, form)
		if w.Code != status {
			t.Errorf("%s %v: status %d, want %d: %s", path, form, w.Code, status, w.Body)
		}
		return strings.TrimSpace(w.Body.String())
	}
	stored := func() []store.SubagentInstructions { return b.ideas[0].SubagentInstructions }

	send(path, url.Values{"text": {"a\r\nb"}, "runners": {"host", "devvm"}}, http.StatusNoContent)
	if got := stored(); len(got) != 1 || got[0].All || got[0].Text != "a\nb" || !slices.Equal(got[0].Runners, []string{"host", "devvm"}) {
		t.Fatalf("stored %+v", got)
	}
	send(path+"/new", url.Values{"text": {"c"}, "all": {"1"}}, http.StatusNoContent)
	if got := stored(); len(got) != 1 || !got[0].All || got[0].Text != "c" {
		t.Errorf("stored %+v", got)
	}
	if msg := send(path, url.Values{"text": {"x"}}, http.StatusBadRequest); msg != "Choose at least one runner." {
		t.Errorf("message %q", msg)
	}
	if msg := send(path, url.Values{"all": {"1"}}, http.StatusBadRequest); msg != "The instructions need a text." {
		t.Errorf("message %q", msg)
	}
	send(path+"/nope", url.Values{"text": {"x"}, "all": {"1"}}, http.StatusNotFound)
	send(path+"/new/delete", nil, http.StatusNoContent)
	if got := stored(); len(got) != 0 {
		t.Errorf("stored %+v after deleting", got)
	}
}
