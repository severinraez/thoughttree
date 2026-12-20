package web

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestArchiveView(t *testing.T) {
	b := houseBackend()
	now := time.Now()
	memos := append(slices.Clone(b.memos["i1"]),
		store.Memo{ID: "m4", Title: "Garage", Content: "# Size\n\nTwo **cars**,\nmaybe &amp; more.\n\n- bikes", ArchivedAt: now.Add(-3 * time.Hour), ArchivedBy: store.ArchivedByUser},
		store.Memo{ID: "m5", Title: "Cellar", ArchivedAt: now.Add(-time.Minute), ArchivedBy: "a1"},
		store.Memo{ID: "m6", Title: "Attic", Content: strings.Repeat("word ", 100), ArchivedAt: now.Add(-10 * time.Minute), ArchivedBy: "gone"},
	)
	v := newArchiveView("i1", memos, b.agents["i1"], now)
	var got []string
	for _, r := range v.Rows {
		got = append(got, strings.Join([]string{r.IdeaID, r.ID, r.By, r.When}, "|"))
	}
	want := []string{
		"i1|m5|the control agent|1 min ago",
		"i1|m6|a former control agent|10 min ago",
		"i1|m4|you|3 h ago",
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if e := v.Rows[2].Excerpt; e != "Size Two cars, maybe & more. bikes" {
		t.Errorf("excerpt = %q", e)
	}
	if e := []rune(v.Rows[1].Excerpt); len(e) > excerptLen+1 || len(e) < excerptLen-5 || e[len(e)-1] != '…' {
		t.Errorf("long excerpt = %q; want about %d characters and an ellipsis", string(e), excerptLen)
	}
	if v.Rows[0].Excerpt != "" {
		t.Errorf("excerpt of an empty memo = %q", v.Rows[0].Excerpt)
	}
}

func TestPageShowsArchive(t *testing.T) {
	b := houseBackend()
	b.memos["i1"] = append(b.memos["i1"], store.Memo{ID: "m4", Title: "Garage <b>", ArchivedAt: time.Now(), ArchivedBy: store.ArchivedByUser})
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	for _, want := range []string{
		`id="archive-list" data-live`,
		`id="archive-toggle" data-live`,
		`data-sidebar-toggle="archive"`,
		`data-sidebar-toggle="updates"`,
		`data-unarchive="/ideas/i1/memos/m4/unarchive" data-restore="m4"`,
		"Garage &lt;b&gt;",
		"Archived by you",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}
