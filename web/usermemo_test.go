package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestUserMemoRequests(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := st.CreateIdea("House")
	if err != nil {
		t.Fatal(err)
	}
	b := houseBackend()
	b.st = st
	h := Handler(b)
	base := "/ideas/" + idea.ID

	w := post(t, h, base+"/user-memos", url.Values{"x": {"500"}, "y": {"300"}})
	id := w.Body.String()
	if w.Code != http.StatusOK || len(id) != 8 || len(b.created) != 1 {
		t.Fatalf("create: %d %q, calls %q", w.Code, id, b.created)
	}
	if w := post(t, h, base+"/user-memos", url.Values{"x": {"a"}}); w.Code != http.StatusBadRequest {
		t.Errorf("create at no place: %d", w.Code)
	}

	save := func(version, title, content string, status int, want userMemoText) {
		t.Helper()
		w := post(t, h, base+"/user-memos/"+id, url.Values{"version": {version}, "title": {title}, "content": {content}})
		var got userMemoText
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != status || got != want {
			t.Errorf("save: %d %q; want %d %+v", w.Code, w.Body, status, want)
		}
	}
	mine := userMemoText{2, "My costs", "a\n\nb"}
	save("1", " My \n costs ", "a\r\n\r\nb", http.StatusOK, mine)
	save("1", "Old", "Old", http.StatusPreconditionFailed, mine)
	if w := get(t, h, base+"/user-memos/"+id); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"title":"My costs"`) {
		t.Errorf("get: %d %q", w.Code, w.Body)
	}
	if w := get(t, h, base+"/user-memos/00000000"); w.Code != http.StatusNotFound {
		t.Errorf("get a missing memo: %d", w.Code)
	}
	if w := post(t, h, base+"/user-memos/"+id, url.Values{"title": {"x"}}); w.Code != http.StatusBadRequest {
		t.Errorf("save without a version: %d", w.Code)
	}

	w = post(t, h, base+"/preview", url.Values{"text": {"## Costs\r\n\r\n<script>alert(1)</script>"}})
	if got := w.Body.String(); !strings.Contains(got, "Costs</h2>") || strings.Contains(got, "<script") {
		t.Errorf("preview: %q", got)
	}
}

// A user memo is marked as such and has an editor instead of a message field.
func TestUserMemoCard(t *testing.T) {
	b := houseBackend()
	idea := b.ideas[0].ID
	b.memos[idea] = append(b.memos[idea], store.Memo{ID: "abcdef12", User: true, Version: 1, Title: "My costs", Content: "## Sum"})
	page := get(t, Handler(b), "/ideas/"+idea).Body.String()
	start := strings.Index(page, `data-user-memo="/ideas/`+idea+`/user-memos/abcdef12"`)
	if start < 0 {
		t.Fatal("no user memo on the page")
	}
	card, _, _ := strings.Cut(page[start:], "</article>")
	for _, want := range []string{"My costs", "Sum</h2>", "data-user-edit", "data-user-view", "data-plain"} {
		if !strings.Contains(card, want) {
			t.Errorf("the card has no %q", want)
		}
	}
	if strings.Contains(card, "/input") {
		t.Error("the card has a message form")
	}
	// Hovering the pill and the button for a new one says so.
	if n := strings.Count(page, "Agents don't see or edit it."); n != 2 {
		t.Errorf("the page says %d times that agents don't see user memos, want 2", n)
	}
	if n := strings.Count(page, "data-user-memo="); n != 1 {
		t.Errorf("%d user memos, want 1", n)
	}
	if !strings.Contains(page, `data-new-user-memo="/ideas/`+idea+`/user-memos"`) {
		t.Error("no button for a new user memo")
	}
}

// In the archive sidebar, only user memos have the pill.
func TestArchivedUserMemo(t *testing.T) {
	b := houseBackend()
	idea := b.ideas[0].ID
	now := time.Now()
	b.memos[idea] = append(b.memos[idea],
		store.Memo{ID: "abcdef12", User: true, Version: 1, Title: "My costs", ArchivedAt: now, ArchivedBy: store.ArchivedByUser},
		store.Memo{ID: "abcdef34", Version: 1, Title: "Old offers", ArchivedAt: now, ArchivedBy: store.ArchivedByUser})
	page := get(t, Handler(b), "/ideas/"+idea).Body.String()
	for id, want := range map[string]bool{"abcdef12": true, "abcdef34": false} {
		_, row, ok := strings.Cut(page, `<div data-archived="`+id+`"`)
		if !ok {
			t.Fatalf("memo %s is not in the sidebar", id)
		}
		row, _, _ = strings.Cut(row, "</li>")
		if got := strings.Contains(row, "only you"); got != want {
			t.Errorf("memo %s has the pill: %v, want %v", id, got, want)
		}
	}
}
