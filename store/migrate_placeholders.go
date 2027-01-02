package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Migration 6, "placeholders as memos": a placeholder on the canvas goes from a
// frame in layout.json, under "new-" and the ID of the input it is for, to a
// memo without content that has "placeholder" set and the input in "for". The
// input stays where it is, on the idea. So do inputs that added to it, which are
// in "for" too. The link that the user drew to it becomes a real one.
//
// Down takes the marks away. What is still empty is an ordinary memo without
// content then, so it refuses without force if there is any.
//
// Like every migration it works on raw JSON, not on Memo or the other types.

var placeholdersAsMemos = migration{name: "placeholders as memos", up: placeholdersUp, down: placeholdersDown}

const oldPlaceholder = "new-"

// oldInput has the fields of an input on an idea that matter here.
type oldInput struct {
	ID     string    `json:"id"`
	Text   string    `json:"text"`
	Time   time.Time `json:"time"`
	AddsTo string    `json:"adds_to"`
	LinkTo string    `json:"link_to"`
}

func placeholdersUp(dir string) error {
	files, err := ideaFiles(dir)
	if err != nil {
		return err
	}
	for _, path := range files.ideas {
		if err := placeholdersOfIdea(filepath.Dir(path)); err != nil {
			return err
		}
	}
	return nil
}

// placeholdersOfIdea converts the placeholders of the idea in dir. The layout
// goes last: until it is written, running this again finds the same
// placeholders and gives them the same memos.
func placeholdersOfIdea(dir string) error {
	layoutPath := filepath.Join(dir, "layout.json")
	layout, err := readRawObject(layoutPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	idea, err := readRawObject(filepath.Join(dir, "idea.json"))
	if err != nil {
		return err
	}
	var inputs []oldInput
	if raw, ok := idea["inputs"]; ok {
		if err := json.Unmarshal(raw, &inputs); err != nil {
			return fmt.Errorf("read %s: inputs: %w", dir, err)
		}
	}
	memoOf := map[string]string{} // by input
	found := false
	for _, key := range slices.Sorted(maps.Keys(layout)) {
		id, ok := strings.CutPrefix(key, oldPlaceholder)
		if !ok {
			continue
		}
		found = true
		i := slices.IndexFunc(inputs, func(in oldInput) bool { return in.ID == id })
		if i >= 0 {
			memo, err := placeholderMemo(dir, inputs, inputs[i])
			if err != nil {
				return err
			}
			for _, in := range inputsFor(inputs, id) {
				memoOf[in] = memo
			}
			layout[memo] = layout[key]
		}
		delete(layout, key)
	}
	if !found {
		return nil
	}
	if err := resultsInMemos(dir, memoOf); err != nil {
		return err
	}
	return writeJSON(layoutPath, layout)
}

// inputsFor returns the input id and those that add to it, directly or not.
func inputsFor(inputs []oldInput, id string) []string {
	ids := []string{id}
	for _, in := range inputs { // the oldest first, so after what it adds to
		if in.AddsTo != "" && slices.Contains(ids, in.AddsTo) && !slices.Contains(ids, in.ID) {
			ids = append(ids, in.ID)
		}
	}
	return ids
}

// placeholderMemo writes the memo for the placeholder of in, with its link, and
// returns its ID.
func placeholderMemo(dir string, inputs []oldInput, in oldInput) (string, error) {
	path := func(kind, id string) string { return filepath.Join(dir, kind, id+".json") }
	// The ID follows from the input's, so that running this again finds it.
	var id string
	for n := 0; ; n++ {
		sum := sha256.Sum256(fmt.Appendf(nil, "%s %d", in.ID, n))
		id = hex.EncodeToString(sum[:4])
		memo, err := readRawObject(path("memos", id))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err == nil {
			var of []string
			if json.Unmarshal(memo["for"], &of) == nil && len(of) > 0 && of[0] == in.ID {
				break
			}
			continue
		}
		if _, err := readRawObject(path("user-memos", id)); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return "", err
		}
	}
	memo := map[string]any{
		"id": id, "version": 1, "content_version": 1, "title": firstLine(in.Text), "content": "",
		"placeholder": true, "for": inputsFor(inputs, in.ID), "created": in.Time, "updated": in.Time,
	}
	if in.LinkTo != "" && validID(in.LinkTo) {
		switch from, err := readRawObject(path("memos", in.LinkTo)); {
		case err == nil:
			if _, archived := from["archived_at"]; archived {
				break
			}
			if err := linkRaw(path("memos", in.LinkTo), from, map[string]string{"id": id}, true); err != nil {
				return "", err
			}
			memo["links"], memo["started_from"] = []any{map[string]string{"id": in.LinkTo}}, in.LinkTo
		case !errors.Is(err, fs.ErrNotExist):
			return "", err
		default: // it may be a user memo, which alone holds the link
			from, err := readRawObject(path("user-memos", in.LinkTo))
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			if err != nil {
				return "", err
			}
			if _, archived := from["archived_at"]; archived {
				break
			}
			if err := linkRaw(path("user-memos", in.LinkTo), from, id, false); err != nil {
				return "", err
			}
		}
	}
	return id, writeJSON(path("memos", id), memo)
}

// linkRaw adds link to the "links" of the memo obj, unless it has it, and stores
// the memo at path. With raise, it raises its version.
func linkRaw(path string, obj rawObject, link any, raise bool) error {
	links, err := rawLinks(path, obj)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(link)
	if err != nil {
		return err
	}
	same := func(l json.RawMessage) bool {
		var b bytes.Buffer
		return json.Compact(&b, l) == nil && bytes.Equal(b.Bytes(), raw)
	}
	if slices.ContainsFunc(links, same) {
		return nil
	}
	if obj["links"], err = json.Marshal(append(links, raw)); err != nil {
		return err
	}
	if raise {
		var version int
		if v, ok := obj["version"]; ok {
			if err := json.Unmarshal(v, &version); err != nil {
				return fmt.Errorf("read %s: version: %w", path, err)
			}
		}
		obj["version"] = json.RawMessage(fmt.Sprint(version + 1))
	}
	return writeJSON(path, obj)
}

// resultsInMemos says in the messages that the idea's subagents still have to
// work on that their result goes into the memos of their inputs, in memoOf.
func resultsInMemos(dir string, memoOf map[string]string) error {
	records, err := filepath.Glob(filepath.Join(dir, "agents", "*.json"))
	if err != nil {
		return err
	}
	for _, path := range records {
		rec, err := readRawObject(path)
		if err != nil {
			return err
		}
		var role string
		if json.Unmarshal(rec["role"], &role) != nil || role != "subagent" {
			continue
		}
		changed := false
		for _, field := range []string{"current", "read", "queue"} {
			raw, ok := rec[field]
			if !ok || string(raw) == "null" {
				continue
			}
			var msgs []rawObject
			if field == "current" {
				var msg rawObject
				err = json.Unmarshal(raw, &msg)
				msgs = []rawObject{msg}
			} else {
				err = json.Unmarshal(raw, &msgs)
			}
			if err != nil {
				return fmt.Errorf("read %s: %s: %w", path, field, err)
			}
			done := false
			for _, msg := range msgs {
				done = resultInMemo(msg, memoOf) || done
			}
			if !done {
				continue
			}
			changed = true
			if field == "current" {
				rec[field], err = json.Marshal(msgs[0])
			} else {
				rec[field], err = json.Marshal(msgs)
			}
			if err != nil {
				return err
			}
		}
		if changed {
			if err := writeJSON(path, rec); err != nil {
				return err
			}
		}
	}
	return nil
}

// resultInMemo sets the "result_memo" of a message that has none, and reports
// whether it did.
func resultInMemo(msg rawObject, memoOf map[string]string) bool {
	if _, ok := msg["result_memo"]; ok {
		return false
	}
	var inputs []string
	var of string
	_ = json.Unmarshal(msg["inputs"], &inputs) // both may be missing
	_ = json.Unmarshal(msg["result_of"], &of)
	for _, id := range append([]string{of}, inputs...) {
		if memo := memoOf[id]; memo != "" {
			msg["result_memo"] = json.RawMessage(`"` + memo + `"`)
			delete(msg, "result_of")
			return true
		}
	}
	return false
}

// firstLine returns the first line of a Markdown text with words in it, cut to
// 80 characters, as a title.
func firstLine(text string) string {
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(strings.TrimLeft(line, "#>*-+ \t"))
		if line == "" || strings.HasPrefix(line, "![") {
			continue
		}
		if r := []rune(line); len(r) > 80 {
			return string(r[:79]) + "…"
		}
		return line
	}
	return "New memo"
}

// placeholdersDown removes what marks a placeholder from every memo.
func placeholdersDown(dir string, force bool) error {
	files, err := ideaFiles(dir)
	if err != nil {
		return err
	}
	marks := []string{"placeholder", "started_from", "for"}
	memos := map[string]rawObject{}
	open := 0
	for _, path := range files.memos {
		obj, err := readRawObject(path)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(marks, func(name string) bool { _, ok := obj[name]; return ok }) {
			continue
		}
		memos[path] = obj
		if string(obj["placeholder"]) == "true" {
			open++
		}
	}
	if open > 0 && !force {
		noun := "placeholders"
		if open == 1 {
			noun = "placeholder"
		}
		return fmt.Errorf("%d %s would become ordinary memos without content; -force accepts that", open, noun)
	}
	for path, obj := range memos {
		for _, name := range marks {
			delete(obj, name)
		}
		if err := writeJSON(path, obj); err != nil {
			return err
		}
	}
	return nil
}
