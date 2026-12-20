// Command seed fills an ideas directory with a sample idea for the link-drag
// mockups.
package main

import (
	"log"
	"os"

	"github.com/severinraez/thoughttree/store"
)

func main() {
	s, err := store.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	idea, err := s.CreateIdea("Weekend trip to the Alps")
	if err != nil {
		log.Fatal(err)
	}
	add := func(title, content, status string) store.Memo {
		m, err := s.CreateMemo(idea.ID, store.Memo{Title: title, Content: content, Status: status})
		if err != nil {
			log.Fatal(err)
		}
		return m
	}
	a := add("Where to go", "Three regions within 4 h by train:\n\n- **Engadin**: lakes, easy hikes\n- **Jungfrau**: classic, crowded\n- **Ticino**: warm, good food", "options")
	b := add("Getting there", "The train is fastest to Engadin (3 h 40). A half-fare card pays off after two trips.", "answer")
	c := add("Where to stay", "Huts need booking 2 weeks ahead in summer. Hotels in Pontresina from CHF 140.", "answer")
	d := add("Packing list", "- Rain jacket\n- Hiking boots\n- Swiss franc cash for huts", "")
	if err := s.LinkMemos(idea.ID, a.ID, b.ID); err != nil {
		log.Fatal(err)
	}
	if err := s.LinkMemos(idea.ID, a.ID, c.ID); err != nil {
		log.Fatal(err)
	}
	_ = d
}
