package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Migration 5, "no status options": the memo status "options" is merged into
// "waiting for user". Up replaces it on memos, in the activities of an idea,
// and in the changes that the records of agents and helpers list. Down has
// nothing to do: older builds know "waiting for user" too. Which memos had
// "options" is then only in the backup that Migrate makes.
//
// Like every migration it works on raw JSON, not on Memo or the other types.

var noStatusOptions = migration{
	name: "no status options",
	up:   statusOptionsUp,
	down: func(string, bool) error { return nil },
}

func statusOptionsUp(dir string) error {
	files, err := ideaFiles(dir)
	if err != nil {
		return err
	}
	for _, path := range files.memos {
		obj, err := readRawObject(path)
		if err != nil {
			return err
		}
		if !replaceOptions(obj) {
			continue
		}
		if err := writeJSON(path, obj); err != nil {
			return err
		}
	}
	for _, idea := range files.ideas {
		ideaDir := filepath.Dir(idea)
		if err := optionsInActivities(filepath.Join(ideaDir, "activity.jsonl")); err != nil {
			return err
		}
		for _, pattern := range []string{"agents/*.json", "helpers/*/*.json"} {
			records, err := filepath.Glob(filepath.Join(ideaDir, pattern))
			if err != nil {
				return err
			}
			for _, path := range records {
				if err := optionsInChanges(path); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// replaceOptions replaces the "status" of obj if it is "options", and reports
// whether it was.
func replaceOptions(obj rawObject) bool {
	var status string
	if json.Unmarshal(obj["status"], &status) != nil || status != "options" {
		return false
	}
	obj["status"] = json.RawMessage(`"waiting for user"`)
	return true
}

// optionsInActivities replaces the status in the lines of an activity.jsonl.
// All other lines stay as they are, also one that a crash cut off.
func optionsInActivities(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var out bytes.Buffer
	changed := false
	for line := range bytes.Lines(data) {
		var obj rawObject
		if json.Unmarshal(line, &obj) != nil || !replaceOptions(obj) {
			out.Write(line)
			continue
		}
		changed = true
		if err := json.NewEncoder(&out).Encode(obj); err != nil { // ends it with a newline
			return fmt.Errorf("convert %s: %w", path, err)
		}
	}
	if !changed {
		return nil
	}
	return writeFile(path, out.Bytes())
}

// optionsInChanges replaces the status in the "changes" of the record of an
// agent or a helper. The record's own "status" is another one.
func optionsInChanges(path string) error {
	rec, err := readRawObject(path)
	if err != nil {
		return err
	}
	raw, ok := rec["changes"]
	if !ok {
		return nil
	}
	var changes []rawObject
	if err := json.Unmarshal(raw, &changes); err != nil {
		return fmt.Errorf("read %s: changes: %w", path, err)
	}
	changed := false
	for _, ch := range changes {
		if replaceOptions(ch) {
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if rec["changes"], err = json.Marshal(changes); err != nil {
		return fmt.Errorf("convert %s: %w", path, err)
	}
	return writeJSON(path, rec)
}
