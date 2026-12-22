package web

import (
	"encoding/json"
	"html/template"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestMemoRefs(t *testing.T) {
	refs := textRefs{memos: memoRefs{
		"be42a04b": {ID: "be42a04b", Title: "Target design: handovers as agent memos (compact cards)"},
		"c49122e3": {ID: "c49122e3", Title: "UX <b>"},
		"28efd907": {ID: "28efd907", Title: "Old", Archived: true},
		"7acc57cd": {ID: "7acc57cd", Title: "Handover: x", Kind: store.KindHandover},
	}}
	chip := `<span class="memo-chip"><a href="#be42a04b" data-jump="be42a04b" class="memo-ref" title="Target design: handovers as agent memos (compact cards) (be42a04b)" rel="nofollow">Target design: handovers as agent memos…</a><button type="button" data-copy-memo="be42a04b" class="memo-copy" title="Copy the memo&#39;s ID"></button></span>`
	for _, tt := range []struct{ name, markdown, html string }{
		{"in text", "see be42a04b, then", "<p>see " + chip + ", then</p>"},
		{"code span", "see `be42a04b`.", "<p>see " + chip + ".</p>"},
		{"in emphasis", "**be42a04b**", "<p><strong>" + chip + "</strong></p>"},
		{"title escaped", "c49122e3",
			`<p><span class="memo-chip"><a href="#c49122e3" data-jump="c49122e3" class="memo-ref" title="UX &lt;b&gt; (c49122e3)" rel="nofollow">UX &lt;b&gt;</a><button type="button" data-copy-memo="c49122e3" class="memo-copy" title="Copy the memo&#39;s ID"></button></span></p>`},
		{"archived", "28efd907",
			`<p><span class="memo-chip"><a href="#archive" data-archived-ref="28efd907" class="memo-ref memo-ref-archived" title="Old (28efd907, archived)" rel="nofollow">Old</a><button type="button" data-copy-memo="28efd907" class="memo-copy" title="Copy the memo&#39;s ID"></button></span></p>`},
		{"agent memo", "7acc57cd",
			`<p><span class="memo-chip memo-chip-agent"><a href="#7acc57cd" data-jump="7acc57cd" class="memo-ref" title="Handover: x (7acc57cd)" rel="nofollow">Handover: x</a><button type="button" data-copy-memo="7acc57cd" class="memo-copy" title="Copy the memo&#39;s ID"></button></span></p>`},
		{"two and a line break", "be42a04b\nc49122e3x", "<p>" + chip + "\nc49122e3x</p>"},
		{"unknown ID", "commit 80b72de1", "<p>commit 80b72de1</p>"},
		{"part of a longer hash", "abe42a04b be42a04b0 be42a04b_", "<p>abe42a04b be42a04b0 be42a04b_</p>"},
		{"in a link", "[be42a04b](https://example.com)", `<p><a href="https://example.com" rel="nofollow">be42a04b</a></p>`},
		{"link to a memo", "[x](#be42a04b)", "<p>" + chip + "</p>"},
		{"code span with more", "`x be42a04b`", "<p><code>x be42a04b</code></p>"},
		{"code block", "```\nbe42a04b\n```", "<pre><code>be42a04b\n</code></pre>"},
	} {
		if got := string(renderMarkdownRefs(tt.markdown, refs)); got != tt.html+"\n" {
			t.Errorf("%s: %s\n got %q\nwant %q", tt.name, tt.markdown, got, tt.html+"\n")
		}
	}
}

// Without the memos, IDs stay text, and raw HTML can't fake a chip's jump.
func TestMemoRefsSanitized(t *testing.T) {
	if got := string(renderMarkdown("be42a04b")); got != "<p>be42a04b</p>\n" {
		t.Errorf("without refs: got %q", got)
	}
	got := string(sanitizer.Sanitize(`<a href="#x" class="evil" data-jump="javascript:x" data-archived-ref="x">a</a>`))
	if strings.Contains(got, "evil") || strings.Contains(got, "data-jump") || strings.Contains(got, "data-archived-ref") {
		t.Errorf("sanitizer kept %q", got)
	}
	got = string(sanitizer.Sanitize(`<button type="submit" data-copy-memo="x" class="evil" title="Delete" formaction="/x">a</button>`))
	if strings.Contains(got, "evil") || strings.Contains(got, "type") || strings.Contains(got, "data-copy-memo") || strings.Contains(got, "formaction") {
		t.Errorf("sanitizer kept %q", got)
	}
}

// Text and thinking in a transcript get chips; tool inputs stay as they are.
func TestMemoRefsInTranscript(t *testing.T) {
	refs := textRefs{memos: memoRefs{"be42a04b": {ID: "be42a04b", Title: "Design"}}}
	for _, kind := range []string{store.EntryText, store.EntryThinking} {
		v := entryViewOf(store.TranscriptEntry{Kind: kind, Text: "see be42a04b"}, time.Now(), nil, refs)
		if !strings.Contains(string(v.HTML), `data-jump="be42a04b" class="memo-ref"`) {
			t.Errorf("%s: no chip in %q", kind, v.HTML)
		}
	}
	v := entryViewOf(store.TranscriptEntry{Kind: store.EntryToolUse, Tool: "mcp__thoughttree__get_memo",
		Input: json.RawMessage(`{"memo_id":"be42a04b"}`)}, time.Now(), nil, refs)
	if strings.Contains(v.Input, "memo-ref") || !strings.Contains(v.Input, "be42a04b") {
		t.Errorf("tool input: %q", v.Input)
	}
}

// Every link to a memo outside of texts is the same chip as in texts: on the
// page (links of memos, updates sidebar) and in an agent's tooltip.
func TestMemoChipEverywhere(t *testing.T) {
	b := houseBackend()
	memos := b.memos["i1"]
	memos[0].Links[1].Archived = true // m1 → m3
	memos[2].Links[0].Archived = true // m3 → m1
	memos[2].ArchivedAt = time.Now()
	b.agents["i1"][2].MemoID = "m3"
	b.agents["i1"][2].AgentMemos = []string{"m2"}
	b.activities = []store.Activity{
		{Time: time.Now(), MemoID: "m2", Kind: store.ActivityUpdated, AgentID: "a3", Role: store.RoleSubagent},
		{Time: time.Now(), MemoID: "m3", Kind: store.ActivityUpdated, AgentID: "a2", Role: store.RoleSubagent},
	}
	s := &server{b: b, now: time.Now, tmpl: template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"))}
	head, err := s.sessionHead("i1", "a3", []string{"m1"})
	if err != nil {
		t.Fatal(err)
	}
	live := string(memoChip(memoRef{ID: "m2", Title: "Balcony alternatives"}))
	archived := string(memoChip(memoRef{ID: "m3", Title: "Windows", Archived: true}))
	started := string(memoChip(memoRef{ID: "m3", Title: "Windows", Archived: true, Started: true}))
	for name, tt := range map[string]struct {
		html, archivedChip string
		live, archived     int
	}{
		"page":    {get(t, Handler(b), "/ideas/i1").Body.String(), archived, 2, 1}, // m1's link and the update; the update
		"tooltip": {head, started, 1, 1},                                           // its note, which it also changed; the memo it was started for
	} {
		if n := strings.Count(tt.html, live); n != tt.live {
			t.Errorf("%s: %d chips of m2, want %d", name, n, tt.live)
		}
		if n := strings.Count(tt.html, tt.archivedChip); n != tt.archived {
			t.Errorf("%s: %d chips of archived m3, want %d", name, n, tt.archived)
		}
		if jumps, chips := strings.Count(tt.html, "data-jump="), strings.Count(tt.html, `class="memo-ref" title=`); jumps != chips {
			t.Errorf("%s: %d links that show a memo, but %d chips", name, jumps, chips)
		}
	}
}
