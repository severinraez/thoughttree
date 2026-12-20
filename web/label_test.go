package web

import (
	"strings"
	"testing"
)

// A label marks the tab title and the header of every page; without one,
// pages are unmarked.
func TestLabel(t *testing.T) {
	for _, path := range []string{"/ideas/i1", "/ideas/new"} {
		body := get(t, Handler(houseBackend(), WithLabel("tree-<x>")), path).Body.String()
		for _, want := range []string{"<title>[tree-&lt;x&gt;] ", ">tree-&lt;x&gt;</span>", "bg-amber-100"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s with a label lacks %s", path, want)
			}
		}
		body = get(t, Handler(houseBackend()), path).Body.String()
		if strings.Contains(body, "<title>[") || strings.Contains(body, "bg-amber-100") {
			t.Errorf("%s without a label is marked", path)
		}
	}
}
