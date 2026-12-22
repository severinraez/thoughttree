package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestUnreadMemos(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	if body := get(t, h, "/ideas/i1").Body.String(); strings.Contains(body, "data-unread=") || strings.Contains(body, "data-unread-mark") {
		t.Error("memos marked though all are seen")
	}
	// m2 was created two hours ago and changed since, but is still new.
	b.memos["i1"][1].Created = time.Now().Add(-2*time.Hour - time.Second)
	b.unread = store.Unread{
		"m2": {New: true, Version: 2, Time: time.Now().Add(-time.Hour)},
		"m3": {Version: 4, Time: time.Now().Add(-3*time.Minute - time.Second)},
	}
	body := get(t, h, "/ideas/i1").Body.String()
	for _, want := range []string{
		`data-see="/ideas/i1/memos/m1/seen">`,
		`data-see="/ideas/i1/memos/m2/seen" data-unread="2">`,
		`data-see="/ideas/i1/memos/m3/seen" data-unread="4">`,
		"</span>new 2 h ago</span>", "</span>updated 3 min ago</span>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if n := strings.Count(body, "data-unread-mark"); n != 2 {
		t.Errorf("%d memos marked, want 2", n)
	}
}

func TestSeeMemo(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	if w := post(t, h, "/ideas/i1/memos/m3/seen", url.Values{"version": {"4"}}); w.Code != http.StatusNoContent {
		t.Errorf("status %d", w.Code)
	}
	if w := post(t, h, "/ideas/i1/memos/m3/seen", url.Values{}); w.Code != http.StatusBadRequest {
		t.Errorf("without a version: status %d", w.Code)
	}
	if want := []string{"i1/m3/4"}; !slices.Equal(b.seen, want) {
		t.Errorf("seen %q, want %q", b.seen, want)
	}
}
