package store

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Migration 3, "reads from transcripts": which memos agents opened is kept in
// an idea's reads.jsonl. Before it, that followed from the get_memo calls in
// the transcripts of agents and helpers, so up collects them from there. Down
// has nothing to do: the transcripts are as they were, and an older build
// ignores reads.jsonl. Going up again adds what was read meanwhile.
//
// Like every migration it works on the JSON as it was then, not on MemoRead or
// TranscriptEntry.

var readsFromTranscripts = migration{
	name: "reads from transcripts",
	up:   readsUp,
	down: func(string, bool) error { return nil },
}

// readV3 is a line of reads.jsonl.
type readV3 struct {
	Time    time.Time `json:"time"`
	MemoID  string    `json:"memo_id"`
	AgentID string    `json:"agent_id"`
	Helper  string    `json:"helper,omitempty"`
}

// readsUp adds the get_memo calls in the transcripts of every idea to its
// reads.jsonl, the first one by each agent or helper for each memo.
func readsUp(dir string) error {
	files, err := ideaFiles(dir)
	if err != nil {
		return err
	}
	for _, idea := range files.ideas {
		if err := readsUpIdea(filepath.Dir(idea)); err != nil {
			return err
		}
	}
	return nil
}

func readsUpIdea(dir string) error {
	path := filepath.Join(dir, "reads.jsonl")
	reads, err := readLines[readV3](path)
	if err != nil {
		return err
	}
	type who struct{ memo, agent, helper string }
	known := map[who]bool{}
	for _, r := range reads {
		known[who{r.MemoID, r.AgentID, r.Helper}] = true
	}
	before := len(reads)
	collect := func(transcript, agent, helper string) error {
		calls, err := memosOpenedIn(transcript)
		if err != nil {
			return err
		}
		for _, r := range calls {
			if k := (who{r.MemoID, agent, helper}); !known[k] {
				known[k] = true
				r.AgentID, r.Helper = agent, helper
				reads = append(reads, r)
			}
		}
		return nil
	}

	agents, err := filepath.Glob(filepath.Join(dir, "transcripts", "*.jsonl"))
	if err != nil {
		return err
	}
	for _, p := range agents {
		if err := collect(p, strings.TrimSuffix(filepath.Base(p), ".jsonl"), ""); err != nil {
			return err
		}
	}
	helpers, err := filepath.Glob(filepath.Join(dir, "helpers", "*", "*.jsonl"))
	if err != nil {
		return err
	}
	for _, p := range helpers {
		if err := collect(p, filepath.Base(filepath.Dir(p)), strings.TrimSuffix(filepath.Base(p), ".jsonl")); err != nil {
			return err
		}
	}
	if len(reads) == before {
		return nil
	}

	slices.SortStableFunc(reads, func(a, b readV3) int { return a.Time.Compare(b.Time) })
	var out bytes.Buffer
	enc := json.NewEncoder(&out) // ends each value with a newline
	for _, r := range reads {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return writeFile(path, out.Bytes())
}

// memosOpenedIn returns the get_memo calls in a transcript, without those that
// failed. Only their times and memos are set.
func memosOpenedIn(transcript string) ([]readV3, error) {
	type entry struct {
		Time    time.Time       `json:"time"`
		Kind    string          `json:"kind"`
		Tool    string          `json:"tool"`
		ToolID  string          `json:"tool_id"`
		Input   json.RawMessage `json:"input"`
		IsError bool            `json:"is_error"`
	}
	entries, err := readLines[entry](transcript)
	if err != nil {
		return nil, err
	}
	failed := map[string]bool{} // by tool ID
	for _, e := range entries {
		if e.Kind == "tool_result" && e.IsError && e.ToolID != "" {
			failed[e.ToolID] = true
		}
	}
	var calls []readV3
	for _, e := range entries {
		if e.Kind != "tool_use" || strings.TrimPrefix(e.Tool, "mcp__thoughttree__") != "get_memo" || failed[e.ToolID] {
			continue
		}
		var in struct {
			MemoID string `json:"memo_id"`
		}
		if json.Unmarshal(e.Input, &in) == nil && in.MemoID != "" {
			calls = append(calls, readV3{Time: e.Time, MemoID: in.MemoID})
		}
	}
	return calls, nil
}
