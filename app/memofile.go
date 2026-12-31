package app

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/severinraez/thoughttree/internal/chapter"
	"github.com/severinraez/thoughttree/store"
)

// A memo's text can come from a file on the machine an agent runs on, and be
// saved to one, over the transfers of files.go: the agent then need not type
// the text. A tool call says everything about the change but the text; the
// change is made, as a whole or not at all, when the file arrives.

// maxMemoFile is how many bytes a file may have to become a memo's text.
const maxMemoFile = 1 << 20

// CreateMemoCommand is CreateMemoOfKind for a text in a file on the machine the
// caller runs on. It returns the shell command that sends the file; the memo is
// created when it arrives, and the command prints its ID.
func (a *App) CreateMemoCommand(c Caller, title, file, kind string, linkTo []string, r MemoReport) (string, error) {
	if err := checkKind(kind); err != nil {
		return "", err
	}
	if strings.TrimSpace(title) == "" {
		return "", errors.New("title is empty")
	}
	for _, id := range linkTo {
		if m, err := a.st.Memo(c.IdeaID, id); err != nil {
			return "", fmt.Errorf("link_to: %w", err)
		} else if m.Archived() {
			return "", fmt.Errorf("link_to: %w", errArchived(id))
		}
	}
	if err := a.checkBeforeText(c, kind != "", r); err != nil {
		return "", err
	}
	c = settled(a.asHelper(c))
	linkTo = slices.Clone(linkTo)
	return a.memoUpload(c, file, func(text string) (string, error) {
		m, err := a.CreateMemoOfKind(c, title, text, kind, linkTo, r)
		if err != nil {
			return "", err
		}
		return a.describeSaved("Created", c, m), nil
	})
}

// UpdateMemoCommand is UpdateMemo for a text in a file on the machine the
// caller runs on. It returns the shell command that sends the file; the memo is
// changed when it arrives. The change is refused if the memo's title, text,
// status or questions have changed since version, both now and then. Unlike in
// UpdateMemo, inputs and links added since do no harm.
func (a *App) UpdateMemoCommand(c Caller, memoID string, version int, title *string, file string, r MemoReport) (string, error) {
	m, err := a.st.Memo(c.IdeaID, memoID)
	if err != nil {
		return "", err
	}
	if m.Archived() {
		return "", errArchived(m.ID)
	}
	if err := unchangedSince(m, version); err != nil {
		return "", err
	}
	if err := a.checkBeforeText(c, m.AgentMemo(), r); err != nil {
		return "", err
	}
	c = settled(a.asHelper(c))
	return a.memoUpload(c, file, func(text string) (string, error) {
		// At anyVersion, writeMemo calls this again if the memo changes before
		// it is stored, so no change can slip in between.
		m, err := a.writeMemo(c, memoID, anyVersion, r, func(m *store.Memo) error {
			if err := unchangedSince(*m, version); err != nil {
				return err
			}
			m.Content = text
			return setTitle(m, title)
		})
		if err != nil {
			return "", err
		}
		return a.describeSaved("Updated", c, m), nil
	})
}

// MemoDownloadCommand returns a memo of the caller's idea, and the shell
// command with which a subagent saves its text, as it is now, to its temp dir.
// The command prints the path it saved the file to.
func (a *App) MemoDownloadCommand(c Caller, memoID string) (m store.Memo, command string, err error) {
	m, err = a.GetMemo(c, memoID)
	if err != nil {
		return m, "", err
	}
	// The version is in the name, so that a later download doesn't replace a
	// file the agent is working on.
	command, err = a.download(c, Transfer{name: fmt.Sprintf("memo-%s-v%d.md", m.ID, m.Version), text: []byte(m.Content)})
	if err != nil {
		return m, "", err
	}
	a.noteRead(a.asHelper(c), m.ID)
	return m, command, nil
}

// settled returns c for use after its tool call: who made the call is known
// by then, and must not be looked up again.
func settled(c Caller) Caller {
	c.ToolUse = ""
	return c
}

// memoUpload returns the command that sends the file at path to save.
func (a *App) memoUpload(c Caller, path string, save func(text string) (string, error)) (string, error) {
	return a.upload(c, path, Transfer{save: func(data []byte) (string, error) {
		data = bytes.TrimPrefix(data, []byte("\ufeff"))
		switch {
		case !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0:
			return "", errors.New("the file is not UTF-8 text. Nothing was changed. Attach other files with add_file")
		case len(bytes.TrimSpace(data)) == 0:
			return "", errors.New("the file is empty. Nothing was changed")
		}
		return save(string(data))
	}})
}

// checkBeforeText checks what can be checked of a change whose text is still
// to come: everything but the headings in the report's changes.
func (a *App) checkBeforeText(c Caller, agentMemo bool, r MemoReport) error {
	if err := checkReport(c, r, agentMemo); err != nil {
		return err
	}
	if err := a.checkWriter(c); err != nil {
		return err
	}
	r.Changes = slices.Clone(r.Changes)
	for i := range r.Changes {
		r.Changes[i].Heading = ""
	}
	_, err := a.checkChange(c, r, agentMemo, "")
	return err
}

// unchangedSince returns an error wrapping store.ErrConflict if m's title,
// text, status or questions have changed since version. Where it is unknown
// when they last did, any change counts.
func unchangedSince(m store.Memo, version int) error {
	changed := m.ContentVersion
	if changed == 0 {
		changed = m.Version
	}
	if version < changed || version > m.Version {
		return fmt.Errorf("memo %s is at version %d, and its text or status last changed in version %d, so not based on your version %d: %w. Nothing was changed. "+
			"Download it again with get_file, work your change into the new text, and call update_memo with the new version", m.ID, m.Version, changed, version, store.ErrConflict)
	}
	return nil
}

// describeSaved tells the agent in the command's output what the tool would
// have returned.
func (a *App) describeSaved(done string, c Caller, m store.Memo) string {
	s := fmt.Sprintf("%s memo %s, now at version %d.", done, m.ID, m.Version)
	if w := a.LinkWarning(c, m); w != "" {
		s += "\nWarning: " + w
	}
	return s
}

// LinkWarning returns what to tell the caller about links in memo m that lead
// nowhere, or "".
func (a *App) LinkWarning(c Caller, m store.Memo) string {
	return chapter.Check(m.Content, m.Questions, func(id string) (string, bool) {
		other, err := a.GetMemo(c, id)
		return other.Content, err == nil
	})
}
