package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Migration 1, "links as records": a memo's links go from ID strings,
// ["ab12cd34"], to records, [{"id": "ab12cd34"}], which can carry
// "archived". Down also removes the archive fields that came with it.
//
// Like every migration it works on raw JSON, not on Memo or Idea.

var linksAsRecords = migration{name: "links as records", up: linksUp, down: linksDown}

// rawObject is a JSON object whose values are left as they are.
type rawObject map[string]json.RawMessage

// linksUp turns every string in a memo's "links" into {"id": s}. Entries
// that are records already stay as they are.
func linksUp(dir string) error {
	files, err := ideaFiles(dir)
	if err != nil {
		return err
	}
	for _, path := range files.memos {
		obj, err := readRawObject(path)
		if err != nil {
			return err
		}
		links, err := rawLinks(path, obj)
		if err != nil || links == nil {
			return err
		}
		changed := false
		for i, l := range links {
			var id string
			if json.Unmarshal(l, &id) != nil {
				continue // a record already
			}
			if links[i], err = json.Marshal(map[string]string{"id": id}); err != nil {
				return err
			}
			changed = true
		}
		if changed {
			if obj["links"], err = json.Marshal(links); err != nil {
				return err
			}
			if err := writeJSON(path, obj); err != nil {
				return err
			}
		}
	}
	return nil
}

// linksDown turns every link record back into its ID string and removes
// "archived_at" from memos and "archive_told_at" from ideas. Archived
// memos would no longer be archived, so unless force is set it refuses if
// there are any, before changing anything.
func linksDown(dir string, force bool) error {
	files, err := ideaFiles(dir)
	if err != nil {
		return err
	}
	memos := make(map[string]rawObject, len(files.memos))
	archived := 0
	for _, path := range files.memos {
		obj, err := readRawObject(path)
		if err != nil {
			return err
		}
		if _, err := rawLinks(path, obj); err != nil {
			return err
		}
		if _, ok := obj["archived_at"]; ok {
			archived++
		}
		memos[path] = obj
	}
	if archived > 0 && !force {
		noun := "memos"
		if archived == 1 {
			noun = "memo"
		}
		return fmt.Errorf("%d archived %s would no longer be archived, and links would lose their archived mark; -force accepts losing the archive", archived, noun)
	}

	for _, path := range files.memos {
		obj := memos[path]
		_, changed := obj["archived_at"]
		delete(obj, "archived_at")
		links, _ := rawLinks(path, obj)
		for i, l := range links {
			var rec struct {
				ID *string `json:"id"`
			}
			if json.Unmarshal(l, &rec) != nil {
				continue // a string already
			}
			if rec.ID == nil {
				return fmt.Errorf("%s: link %s has no id", path, l)
			}
			if links[i], err = json.Marshal(*rec.ID); err != nil {
				return err
			}
			changed = true
		}
		if links != nil {
			if obj["links"], err = json.Marshal(links); err != nil {
				return err
			}
		}
		if changed {
			if err := writeJSON(path, obj); err != nil {
				return err
			}
		}
	}
	for _, path := range files.ideas {
		obj, err := readRawObject(path)
		if err != nil {
			return err
		}
		if _, ok := obj["archive_told_at"]; !ok {
			continue
		}
		delete(obj, "archive_told_at")
		if err := writeJSON(path, obj); err != nil {
			return err
		}
	}
	return nil
}

// ideaFileList lists the idea.json and memo files of an ideas folder.
type ideaFileList struct {
	ideas, memos []string
}

// ideaFiles returns the idea.json and memos/*.json files of every idea
// folder in dir: a folder whose name is an ID and that holds an idea.json.
func ideaFiles(dir string) (ideaFileList, error) {
	var list ideaFileList
	entries, err := os.ReadDir(dir)
	if err != nil {
		return list, err
	}
	for _, e := range entries {
		if !e.IsDir() || !validID(e.Name()) {
			continue
		}
		ideaFile := filepath.Join(dir, e.Name(), "idea.json")
		if _, err := os.Stat(ideaFile); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return list, err
		}
		list.ideas = append(list.ideas, ideaFile)
		memoDir := filepath.Join(dir, e.Name(), "memos")
		memos, err := os.ReadDir(memoDir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return list, err
		}
		for _, m := range memos {
			name := m.Name()
			if m.Type().IsRegular() && strings.HasSuffix(name, ".json") && !strings.HasPrefix(name, ".") {
				list.memos = append(list.memos, filepath.Join(memoDir, name))
			}
		}
	}
	return list, nil
}

func readRawObject(path string) (rawObject, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var obj rawObject
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if obj == nil {
		return nil, fmt.Errorf("read %s: not a JSON object", path)
	}
	return obj, nil
}

// rawLinks returns the entries of obj's "links", or nil if it has none.
func rawLinks(path string, obj rawObject) ([]json.RawMessage, error) {
	raw, ok := obj["links"]
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	var links []json.RawMessage
	if err := json.Unmarshal(raw, &links); err != nil {
		return nil, fmt.Errorf("read %s: links: %w", path, err)
	}
	return links, nil
}
