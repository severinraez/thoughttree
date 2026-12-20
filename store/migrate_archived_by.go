package store

import (
	"encoding/json"
	"fmt"
)

// Migration 2, "archived by": an archived memo records who archived it, in
// "archived_by": "user" or the ID of the control agent that did. Before it,
// only the user could archive, so up sets "user" on every archived memo that
// has no "archived_by" yet. Down removes the field.
//
// Like every migration it works on raw JSON, not on Memo.

var archivedBy = migration{name: "archived by", up: archivedByUp, down: archivedByDown}

// archivedByUser is "user" as JSON. It is spelled out here rather than taken
// from ArchivedByUser, which may change.
var archivedByUser = json.RawMessage(`"user"`)

// archivedByUp sets "archived_by": "user" on every memo that has
// "archived_at" and no "archived_by".
func archivedByUp(dir string) error {
	files, err := ideaFiles(dir)
	if err != nil {
		return err
	}
	for _, path := range files.memos {
		obj, err := readRawObject(path)
		if err != nil {
			return err
		}
		_, archived := obj["archived_at"]
		_, by := obj["archived_by"]
		if !archived || by {
			continue
		}
		obj["archived_by"] = archivedByUser
		if err := writeJSON(path, obj); err != nil {
			return err
		}
	}
	return nil
}

// archivedByDown removes "archived_by" from every memo. Memos an agent
// archived would afterwards look as if the user had, so unless force is set
// it refuses if there are any, before changing anything.
func archivedByDown(dir string, force bool) error {
	files, err := ideaFiles(dir)
	if err != nil {
		return err
	}
	memos := make(map[string]rawObject, len(files.memos))
	byAgent := 0
	for _, path := range files.memos {
		obj, err := readRawObject(path)
		if err != nil {
			return err
		}
		if raw, ok := obj["archived_by"]; ok {
			var by string
			if json.Unmarshal(raw, &by) != nil || by != "user" {
				byAgent++
			}
		}
		memos[path] = obj
	}
	if byAgent > 0 && !force {
		noun := "memos were"
		if byAgent == 1 {
			noun = "memo was"
		}
		return fmt.Errorf("%d %s archived by an agent and would look as if the user had archived them; -force accepts losing who archived them", byAgent, noun)
	}
	for _, path := range files.memos {
		obj := memos[path]
		if _, ok := obj["archived_by"]; !ok {
			continue
		}
		delete(obj, "archived_by")
		if err := writeJSON(path, obj); err != nil {
			return err
		}
	}
	return nil
}
