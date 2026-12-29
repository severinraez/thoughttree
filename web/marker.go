package web

import (
	"encoding/json"
	"net/http"

	"github.com/severinraez/thoughttree/store"
)

// The user's highlights in the text of memos; marker.ts finds and draws them.

// setHighlights gives the page the highlights of the memos on it.
func (p *ideaPage) setHighlights(all store.Highlights) {
	p.Highlights = store.Highlights{}
	for _, m := range p.Memos {
		if hs := all[m.ID]; len(hs) > 0 {
			p.Highlights[m.ID] = hs
		}
	}
}

// highlight changes the highlights of a memo: it removes those with the IDs in
// the fields "remove", and adds the one in "add", a store.Highlight as JSON.
// Either may be missing. Like move, it answers without a page.
func (s *server) highlight(w http.ResponseWriter, r *http.Request) {
	var add *store.Highlight
	if v := r.FormValue("add"); v != "" {
		if err := json.Unmarshal([]byte(v), &add); err != nil {
			http.Error(w, "add: "+err.Error(), http.StatusBadRequest)
			return
		}
	}
	remove := r.Form["remove"]
	if add == nil && len(remove) == 0 {
		http.Error(w, "nothing to add or remove", http.StatusBadRequest)
		return
	}
	if err := s.b.ChangeHighlights(r.PathValue("id"), r.PathValue("memo"), add, remove); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
