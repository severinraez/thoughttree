package store

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Migration 4, "questions as a list": a memo's questions go from one Markdown
// text, "1. A?\n2. B?", to a list of Markdown texts without numbers,
// ["A?", "B?"]. Up splits a text that is nothing but one list into its items,
// and keeps any other text as a single question. Down writes the questions as
// one numbered list, which up splits into the same questions again.
//
// Like every migration it works on raw JSON, not on Memo. It reads the
// Markdown itself, since what a library makes of it may change.

var questionsAsList = migration{name: "questions as a list", up: questionsUp, down: questionsDown}

// questionsUp turns every memo's "questions" that is a string into a list. One
// that is a list already stays as it is.
func questionsUp(dir string) error {
	return convertQuestions(dir, func(path string, raw json.RawMessage) ([]byte, error) {
		var text string
		if json.Unmarshal(raw, &text) != nil {
			var list []string
			if err := json.Unmarshal(raw, &list); err != nil {
				return nil, fmt.Errorf("read %s: questions: %w", path, err)
			}
			return raw, nil
		}
		if strings.TrimSpace(text) == "" {
			return nil, nil
		}
		return json.Marshal(splitQuestions(text))
	})
}

// questionsDown turns every memo's "questions" that is a list into a string.
func questionsDown(dir string, _ bool) error {
	return convertQuestions(dir, func(path string, raw json.RawMessage) ([]byte, error) {
		var list []string
		if json.Unmarshal(raw, &list) != nil {
			var text string
			if err := json.Unmarshal(raw, &text); err != nil {
				return nil, fmt.Errorf("read %s: questions: %w", path, err)
			}
			return raw, nil
		}
		if len(list) == 0 {
			return nil, nil
		}
		return json.Marshal(joinQuestions(list))
	})
}

// convertQuestions replaces the "questions" of every memo that has some by
// what convert returns for them, or removes them if that is nil.
func convertQuestions(dir string, convert func(path string, raw json.RawMessage) ([]byte, error)) error {
	files, err := ideaFiles(dir)
	if err != nil {
		return err
	}
	for _, path := range files.memos {
		obj, err := readRawObject(path)
		if err != nil {
			return err
		}
		raw, ok := obj["questions"]
		if !ok {
			continue
		}
		converted, err := convert(path, raw)
		if err != nil {
			return err
		}
		if string(converted) == string(raw) {
			continue
		}
		if converted == nil {
			delete(obj, "questions")
		} else {
			obj["questions"] = converted
		}
		if err := writeJSON(path, obj); err != nil {
			return err
		}
	}
	return nil
}

// questionItem matches the first line of a list item: marker, spaces, text.
var questionItem = regexp.MustCompile(`^([-*+]|\d{1,9}[.)])( {1,4})(\S.*)$`)

// splitQuestions returns the items of text, without their markers, if it is
// nothing but one Markdown list. What is indented below an item, such as a
// list of options, is part of it. Any other text is returned as one question.
// In doubt it is not split.
func splitQuestions(text string) []string {
	text = strings.TrimSpace(text)
	whole := []string{text}
	var items []string
	var kind byte     // the end of the items' marker: another one begins another list
	var indent string // of what belongs to the current item
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		m := questionItem.FindStringSubmatch(line)
		switch {
		case m != nil && !isRule(line):
			end := m[1][len(m[1])-1]
			if len(items) > 0 && end != kind {
				return whole
			}
			kind, indent = end, strings.Repeat(" ", len(m[1])+len(m[2]))
			items = append(items, m[3])
		case len(items) == 0:
			return whole
		case strings.TrimSpace(line) == "":
			items[len(items)-1] += "\n"
		case strings.HasPrefix(line, indent):
			items[len(items)-1] += "\n" + line[len(indent):]
		default:
			return whole
		}
	}
	for i := range items {
		items[i] = strings.TrimSpace(items[i])
	}
	return items
}

// isRule reports whether a line is a horizontal rule, such as "* * *".
func isRule(line string) bool {
	s := strings.ReplaceAll(line, " ", "")
	return len(s) >= 3 && (strings.Trim(s, "-") == "" || strings.Trim(s, "*") == "")
}

// joinQuestions returns the questions as one numbered list.
func joinQuestions(questions []string) string {
	var b strings.Builder
	for i, q := range questions {
		marker := fmt.Sprintf("%d. ", i+1)
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(marker)
		for j, line := range strings.Split(q, "\n") {
			if j > 0 {
				b.WriteString("\n")
				if line != "" {
					b.WriteString(strings.Repeat(" ", len(marker)))
				}
			}
			b.WriteString(line)
		}
	}
	return b.String()
}
