package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Store keeps ideas, memos and agent records in a directory, one
// subdirectory per idea. A Store is safe for concurrent use.
type Store struct {
	dir string
	mu  sync.RWMutex
}

// Open returns a Store for dir, creating the directory if it is missing. It
// migrates the directory up to the latest schema version first (see
// Migrate), and fails if the directory's version is newer than this build
// knows or a migration down did not finish.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	if err := openSchema(dir, log.Printf); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

// Ideas returns all ideas, oldest first.
func (s *Store) Ideas() ([]Idea, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ideas()
}

// ideas is Ideas for callers that hold s.mu.
func (s *Store) ideas() ([]Idea, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("list ideas: %w", err)
	}
	ideas := []Idea{}
	for _, e := range entries {
		if !e.IsDir() || !validID(e.Name()) {
			continue
		}
		var idea Idea
		err := readJSON(s.ideaFile(e.Name()), &idea)
		if errors.Is(err, fs.ErrNotExist) {
			continue // not an idea folder
		}
		if err != nil {
			return nil, err
		}
		ideas = append(ideas, idea)
	}
	sortOldestFirst(ideas, func(i Idea) (time.Time, string) { return i.Created, i.ID })
	return ideas, nil
}

// CreateIdea creates an idea with the given title and returns it.
func (s *Store) CreateIdea(title string) (Idea, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createIdea(Idea{Title: title})
}

// createIdea stores idea as a new one, with an ID and the time. The caller
// holds s.mu.
func (s *Store) createIdea(idea Idea) (Idea, error) {
	id, err := s.unusedID(func(id string) string { return s.ideaDir(id) })
	if err != nil {
		return Idea{}, err
	}
	idea.ID, idea.Created = id, now()
	for _, sub := range []string{"memos", "agents"} {
		if err := os.MkdirAll(filepath.Join(s.ideaDir(id), sub), 0o755); err != nil {
			return Idea{}, fmt.Errorf("create idea: %w", err)
		}
	}
	if err := writeJSON(s.ideaFile(id), idea); err != nil {
		return Idea{}, err
	}
	return idea, nil
}

// UntitledIdea is the title of an idea that has none yet.
const UntitledIdea = "Untitled idea"

// UntouchedIdea returns an untitled idea that the user has done nothing with
// yet. If there is none, it creates one that allows the given runners, and
// created is true. TitleIdea or RenameIdea give it its title later.
func (s *Store) UntouchedIdea(r IdeaRunners) (idea Idea, created bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ideas, err := s.ideas()
	if err != nil {
		return Idea{}, false, err
	}
	for _, idea := range ideas {
		if ok, err := s.untouched(idea); err != nil {
			return Idea{}, false, err
		} else if ok {
			return idea, false, nil
		}
	}
	idea, err = s.createIdea(Idea{Title: UntitledIdea, Untitled: true, Runners: r})
	return idea, err == nil, err
}

// untouched reports whether the idea is untitled and has no inputs, no memos,
// also archived ones, and no settings of its own. The caller holds s.mu.
func (s *Store) untouched(idea Idea) (bool, error) {
	if !idea.Untitled || len(idea.Inputs) > 0 || len(idea.SettingsChanged) > 0 || len(idea.SubagentInstructions) > 0 ||
		len(idea.CLIKeys) > 0 || idea.Effort != (IdeaEffort{}) {
		return false, nil
	}
	memos, err := readAll[Memo](filepath.Join(s.ideaDir(idea.ID), "memos"))
	if err != nil || len(memos) > 0 {
		return false, err
	}
	notes, err := s.userMemos(idea.ID)
	return err == nil && len(notes) == 0, err
}

// Idea returns the idea with the given ID.
func (s *Store) Idea(id string) (Idea, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.idea(id)
}

// Memos returns the memos of an idea, oldest first.
func (s *Store) Memos(ideaID string) ([]Memo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return nil, err
	}
	memos, err := readAll[Memo](filepath.Join(s.ideaDir(ideaID), "memos"))
	if err != nil {
		return nil, err
	}
	sortOldestFirst(memos, func(m Memo) (time.Time, string) { return m.Created, m.ID })
	return memos, nil
}

// Memo returns one memo of an idea.
func (s *Store) Memo(ideaID, memoID string) (Memo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.memo(ideaID, memoID)
}

// CreateMemo stores m as a new memo of the idea. It sets the memo's ID,
// Version, Created and Updated, and returns the stored memo.
func (s *Store) CreateMemo(ideaID string, m Memo) (Memo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return Memo{}, err
	}
	id, err := s.unusedMemoID(ideaID)
	if err != nil {
		return Memo{}, err
	}
	m.ID = id
	m.Version = 1
	m.ContentVersion = 1
	m.Created = now()
	m.Updated = m.Created
	if err := writeJSON(s.memoFile(ideaID, id), m); err != nil {
		return Memo{}, err
	}
	return m, nil
}

// UpdateMemo replaces the stored memo with ID m.ID by m. It keeps the stored
// Created time, sets Version and Updated, and returns the stored memo.
//
// Callers read the memo, change it and pass it back. If the stored memo was
// changed in between, m.Version is no longer the stored version: UpdateMemo
// then changes nothing and returns an error wrapping ErrConflict.
//
// A placeholder that gets content or questions is none any more, and counts as
// created then. No memo becomes a placeholder: that is refused with an error.
func (s *Store) UpdateMemo(ideaID string, m Memo) (Memo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.memo(ideaID, m.ID)
	if err != nil {
		return Memo{}, err
	}
	if old.Archived() {
		return Memo{}, archived(m.ID)
	}
	if m.Version != old.Version {
		return Memo{}, fmt.Errorf("memo %s is at version %d, not %d: %w", m.ID, old.Version, m.Version, ErrConflict)
	}
	m.Version++
	m.ContentVersion = old.ContentVersion
	if !m.sameContent(old) {
		m.ContentVersion = m.Version
	}
	m.Created = old.Created
	m.Updated = now()
	if m.Placeholder && !old.Placeholder {
		return Memo{}, fmt.Errorf("memo %s cannot become a placeholder", m.ID)
	}
	if old.Placeholder && !m.Empty() {
		m.Placeholder, m.StartedFrom, m.For = false, "", nil
		m.Created = m.Updated
	}
	if err := writeJSON(s.memoFile(ideaID, m.ID), m); err != nil {
		return Memo{}, err
	}
	return m, nil
}

// LinkMemos links memos a and b, storing the link on both. Linking memos
// that are already linked does nothing. A memo cannot be linked to itself.
func (s *Store) LinkMemos(ideaID, a, b string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a == b {
		return fmt.Errorf("link memo %s to itself", a)
	}
	ma, err := s.memo(ideaID, a)
	if err != nil {
		return err
	}
	mb, err := s.memo(ideaID, b)
	if err != nil {
		return err
	}
	for _, m := range []Memo{ma, mb} {
		if m.Archived() {
			return archived(m.ID)
		}
	}
	t := now()
	for _, p := range []struct {
		m     *Memo
		other string
	}{{&ma, b}, {&mb, a}} {
		if p.m.hasLink(p.other) {
			continue
		}
		p.m.Links = append(p.m.Links, Link{ID: p.other})
		p.m.Version++
		p.m.Updated = t
		if err := writeJSON(s.memoFile(ideaID, p.m.ID), *p.m); err != nil {
			return err
		}
	}
	return nil
}

// UnlinkMemos removes the link between memos a and b from both. It reports
// whether they were linked. The link of an archived memo cannot be removed:
// it is kept to restore the memo with.
func (s *Store) UnlinkMemos(ideaID, a, b string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ma, err := s.memo(ideaID, a)
	if err != nil {
		return false, err
	}
	mb, err := s.memo(ideaID, b)
	if err != nil {
		return false, err
	}
	for _, m := range []Memo{ma, mb} {
		if m.Archived() {
			return false, archived(m.ID)
		}
	}
	t := now()
	found := false
	for _, p := range []struct {
		m     *Memo
		other string
	}{{&ma, b}, {&mb, a}} {
		if !p.m.hasLink(p.other) {
			continue
		}
		found = true
		p.m.Links = slices.DeleteFunc(slices.Clone(p.m.Links), func(l Link) bool { return l.ID == p.other })
		p.m.Version++
		p.m.Updated = t
		if err := writeJSON(s.memoFile(ideaID, p.m.ID), *p.m); err != nil {
			return false, err
		}
	}
	return found, nil
}

// NoteLinkChange notes in the idea that the user linked (linked) or unlinked
// memos a and b, to tell the control agent later. A change that undoes one
// noted before cancels it, so that only the net change is told.
func (s *Store) NoteLinkChange(ideaID, a, b string, linked bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idea, err := s.idea(ideaID)
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(idea.LinkChanges, func(c LinkChange) bool { return c.joins(a, b) }); i >= 0 {
		if idea.LinkChanges[i].Linked == linked {
			return nil
		}
		idea.LinkChanges = slices.Delete(slices.Clone(idea.LinkChanges), i, i+1)
	} else {
		idea.LinkChanges = append(idea.LinkChanges, LinkChange{A: a, B: b, Linked: linked})
	}
	return writeJSON(s.ideaFile(ideaID), idea)
}

// TakeLinkChanges returns the link changes noted by NoteLinkChange and
// forgets them.
func (s *Store) TakeLinkChanges(ideaID string) ([]LinkChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idea, err := s.idea(ideaID)
	if err != nil || len(idea.LinkChanges) == 0 {
		return nil, err
	}
	changes := idea.LinkChanges
	idea.LinkChanges = nil
	return changes, writeJSON(s.ideaFile(ideaID), idea)
}

// ArchiveMemo archives a memo on behalf of by (ArchivedByUser or an agent
// ID): it sets its ArchivedAt and ArchivedBy and marks its links archived, on
// both memos that store each of them. It raises the version of every memo it
// changes, so that an update based on what a neighbour was before is refused.
// Archiving an archived memo does nothing and reports false.
func (s *Store) ArchiveMemo(ideaID, memoID, by string) (bool, error) {
	if by == "" {
		return false, errors.New("archive memo: archived by nobody")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.memo(ideaID, memoID)
	if err != nil {
		return false, err
	}
	if m.Archived() {
		return false, nil
	}
	t := now()
	// The neighbours first: if one fails, the memo is not archived yet and
	// archiving it again finishes the job.
	for i, l := range m.Links {
		m.Links[i].Archived = true
		other, err := s.memo(ideaID, l.ID)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		for j := range other.Links {
			if other.Links[j].ID == memoID {
				other.Links[j].Archived = true
			}
		}
		other.Version++
		other.Updated = t
		if err := writeJSON(s.memoFile(ideaID, other.ID), other); err != nil {
			return false, err
		}
	}
	m.ArchivedAt = t
	m.ArchivedBy = by
	m.Version++
	m.Updated = t
	if err := writeJSON(s.memoFile(ideaID, memoID), m); err != nil {
		return false, err
	}
	return true, nil
}

// UnarchiveMemo restores an archived memo: it clears its ArchivedAt and
// ArchivedBy, sets its UnarchivedAt and marks its links no longer archived,
// on both memos, unless the memo at the other end is archived itself. Like
// ArchiveMemo it raises the version of every memo it changes. Unarchiving a
// memo that is not archived does nothing and reports false.
func (s *Store) UnarchiveMemo(ideaID, memoID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.memo(ideaID, memoID)
	if err != nil {
		return false, err
	}
	if !m.Archived() {
		return false, nil
	}
	t := now()
	// The neighbours first, as in ArchiveMemo: if one fails, the memo is
	// still archived and unarchiving it again finishes the job.
	for i, l := range m.Links {
		other, err := s.memo(ideaID, l.ID)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		if other.Archived() {
			continue // the link stays archived
		}
		m.Links[i].Archived = false
		changed := false
		for j := range other.Links {
			if other.Links[j].ID == memoID && other.Links[j].Archived {
				other.Links[j].Archived = false
				changed = true
			}
		}
		if !changed {
			continue
		}
		other.Version++
		other.Updated = t
		if err := writeJSON(s.memoFile(ideaID, other.ID), other); err != nil {
			return false, err
		}
	}
	m.ArchivedAt = time.Time{}
	m.ArchivedBy = ""
	m.UnarchivedAt = t
	m.Version++
	m.Updated = t
	if err := writeJSON(s.memoFile(ideaID, memoID), m); err != nil {
		return false, err
	}
	return true, nil
}

// SetArchiveToldAt stores up to which archive time the control agent of an
// idea has been told about archived memos.
func (s *Store) SetArchiveToldAt(ideaID string, t time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idea, err := s.idea(ideaID)
	if err != nil {
		return err
	}
	idea.ArchiveToldAt = t
	return writeJSON(s.ideaFile(ideaID), idea)
}

// SetControlHandover stores the ID of the control agents' handover memo.
func (s *Store) SetControlHandover(ideaID, memoID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idea, err := s.idea(ideaID)
	if err != nil {
		return err
	}
	idea.ControlHandover = memoID
	return writeJSON(s.ideaFile(ideaID), idea)
}

// RenameIdea stores another title for an idea, which must not be empty. It
// reports whether the title changed.
func (s *Store) RenameIdea(ideaID, title string) (bool, error) {
	if title == "" {
		return false, ErrIdeaTitle
	}
	return s.changeIdea(ideaID, func(idea *Idea) bool {
		if idea.Title == title && !idea.Untitled {
			return false
		}
		idea.Title, idea.Untitled = title, false
		return true
	})
}

// TitleIdea gives an idea its title if it has none yet. It reports whether it
// did.
func (s *Store) TitleIdea(ideaID, title string) (bool, error) {
	return s.changeIdea(ideaID, func(idea *Idea) bool {
		if !idea.Untitled {
			return false
		}
		idea.Title, idea.Untitled = title, false
		return true
	})
}

// SetIdeaRunners stores the runners an idea allows and its default runner,
// as given: checking them is up to the caller. It reports whether they
// changed.
func (s *Store) SetIdeaRunners(ideaID string, r IdeaRunners) (bool, error) {
	return s.changeIdea(ideaID, func(idea *Idea) bool {
		if slices.Equal(idea.Runners.Allowed, r.Allowed) && idea.Runners.Default == r.Default {
			return false
		}
		idea.Runners = IdeaRunners{Allowed: slices.Clone(r.Allowed), Default: r.Default}
		return true
	})
}

// SetIdeaInstructions stores the user's instructions for an idea's control
// agent. It reports whether they changed.
func (s *Store) SetIdeaInstructions(ideaID, instructions string) (bool, error) {
	return s.changeIdea(ideaID, func(idea *Idea) bool {
		if idea.Instructions == instructions {
			return false
		}
		idea.Instructions = instructions
		return true
	})
}

// SetIdeaEffort lets change set the effort levels of an idea's agents, and
// stores them. Checking them is up to the caller. It reports whether they
// changed.
func (s *Store) SetIdeaEffort(ideaID string, change func(*IdeaEffort)) (bool, error) {
	return s.changeIdea(ideaID, func(idea *Idea) bool {
		before := idea.Effort
		change(&idea.Effort)
		return idea.Effort != before
	})
}

// NoteSettingChange notes that the user changed one of the idea's settings
// (SettingRunners or SettingInstructions), so that the control agent can be
// told with TakeSettingChanges. Noting a setting twice keeps it once.
func (s *Store) NoteSettingChange(ideaID, setting string) error {
	_, err := s.changeIdea(ideaID, func(idea *Idea) bool {
		if slices.Contains(idea.SettingsChanged, setting) {
			return false
		}
		idea.SettingsChanged = append(idea.SettingsChanged, setting)
		return true
	})
	return err
}

// TakeSettingChanges returns the settings noted by NoteSettingChange and
// forgets them.
func (s *Store) TakeSettingChanges(ideaID string) ([]string, error) {
	var changed []string
	_, err := s.changeIdea(ideaID, func(idea *Idea) bool {
		changed, idea.SettingsChanged = idea.SettingsChanged, nil
		return len(changed) > 0
	})
	return changed, err
}

// changeIdea applies change to the stored idea and writes it back if change
// reports that it changed anything. It reports what change did.
func (s *Store) changeIdea(ideaID string, change func(*Idea) bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idea, err := s.idea(ideaID)
	if err != nil {
		return false, err
	}
	if !change(&idea) {
		return false, nil
	}
	return true, writeJSON(s.ideaFile(ideaID), idea)
}

// Layout returns the positions and sizes of an idea's memos. A memo without a
// stored position is missing from it.
func (s *Store) Layout(ideaID string) (Layout, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return nil, err
	}
	return s.layout(ideaID)
}

// SetPosition stores the position of one memo and keeps its size. It does not
// change the memo.
func (s *Store) SetPosition(ideaID, memoID string, p Position) error {
	return s.setFrame(ideaID, memoID, func(f *Frame) { f.X, f.Y = p.X, p.Y })
}

// SetSize stores the size of one memo and keeps its position. It does not
// change the memo.
func (s *Store) SetSize(ideaID, memoID string, size Size) error {
	return s.setFrame(ideaID, memoID, func(f *Frame) { f.W, f.H = size.W, size.H })
}

// setFrame changes the frame of one memo in the stored layout.
func (s *Store) setFrame(ideaID, memoID string, change func(*Frame)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.canvasMemo(ideaID, memoID)
	if err != nil {
		return err
	}
	if m.Archived() {
		return archived(memoID)
	}
	l, err := s.layout(ideaID)
	if err != nil {
		return err
	}
	f := l[memoID]
	change(&f)
	l[memoID] = f
	return writeJSON(s.layoutFile(ideaID), l)
}

// SetLayout replaces the positions and sizes of all of the idea's memos. Memos
// that are not in l have neither afterwards.
func (s *Store) SetLayout(ideaID string, l Layout) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return err
	}
	return writeJSON(s.layoutFile(ideaID), l)
}

// AddInput adds in to the memo memoID of the idea, or to the idea itself if
// memoID is "". It sets the input's ID and Time and returns the stored input.
func (s *Store) AddInput(ideaID, memoID string, in Input) (Input, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, err := newID()
	if err != nil {
		return Input{}, err
	}
	in.ID = id
	in.Time = now()
	if memoID == "" {
		idea, err := s.idea(ideaID)
		if err != nil {
			return Input{}, err
		}
		idea.Inputs = append(idea.Inputs, in)
		return in, writeJSON(s.ideaFile(ideaID), idea)
	}
	m, err := s.memo(ideaID, memoID)
	if err != nil {
		return Input{}, err
	}
	if m.Archived() {
		return Input{}, archived(memoID)
	}
	m.Version++
	in.Version = m.Version
	m.Inputs = append(m.Inputs, in)
	return in, writeJSON(s.memoFile(ideaID, memoID), m)
}

// SearchMemos returns the memos of an idea whose title, content or questions
// contain query, ignoring case, oldest first.
func (s *Store) SearchMemos(ideaID, query string) ([]Memo, error) {
	memos, err := s.Memos(ideaID)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(query)
	return slices.DeleteFunc(memos, func(m Memo) bool {
		return !strings.Contains(strings.ToLower(m.DisplayTitle()), q) &&
			!strings.Contains(strings.ToLower(m.Content), q) &&
			!slices.ContainsFunc(m.Questions, func(s string) bool { return strings.Contains(strings.ToLower(s), q) })
	}), nil
}

// Agents returns the agent records of an idea, oldest first.
func (s *Store) Agents(ideaID string) ([]AgentRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return nil, err
	}
	recs, err := readAll[AgentRecord](filepath.Join(s.ideaDir(ideaID), "agents"))
	if err != nil {
		return nil, err
	}
	sortOldestFirst(recs, func(r AgentRecord) (time.Time, string) { return r.Created, r.ID })
	return recs, nil
}

// Agent returns one agent record of an idea.
func (s *Store) Agent(ideaID, agentID string) (AgentRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return AgentRecord{}, err
	}
	if !validID(agentID) {
		return AgentRecord{}, invalidID("agent", agentID)
	}
	var rec AgentRecord
	if err := readJSON(s.agentFile(ideaID, agentID), &rec); err != nil {
		return AgentRecord{}, notFound("agent", agentID, err)
	}
	return rec, nil
}

// SaveAgent writes rec, creating or replacing the record. rec.IdeaID must
// name an existing idea. SaveAgent sets rec.ID and rec.Created if they are
// empty, and always sets rec.Updated. It returns the stored record.
func (s *Store) SaveAgent(rec AgentRecord) (AgentRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec.IdeaID == "" {
		return AgentRecord{}, errors.New("save agent: no idea ID")
	}
	if _, err := s.idea(rec.IdeaID); err != nil {
		return AgentRecord{}, err
	}
	if rec.ID == "" {
		id, err := s.unusedID(func(id string) string { return s.agentFile(rec.IdeaID, id) })
		if err != nil {
			return AgentRecord{}, err
		}
		rec.ID = id
	} else if !validID(rec.ID) {
		return AgentRecord{}, invalidID("agent", rec.ID)
	}
	rec.Updated = now()
	if rec.Created.IsZero() {
		rec.Created = rec.Updated
	}
	if err := writeJSON(s.agentFile(rec.IdeaID, rec.ID), rec); err != nil {
		return AgentRecord{}, err
	}
	return rec, nil
}

// idea reads an idea. The caller holds s.mu.
func (s *Store) idea(id string) (Idea, error) {
	if !validID(id) {
		return Idea{}, invalidID("idea", id)
	}
	var idea Idea
	if err := readJSON(s.ideaFile(id), &idea); err != nil {
		return Idea{}, notFound("idea", id, err)
	}
	return idea, nil
}

// memo reads a memo. The caller holds s.mu.
func (s *Store) memo(ideaID, memoID string) (Memo, error) {
	if _, err := s.idea(ideaID); err != nil {
		return Memo{}, err
	}
	if !validID(memoID) {
		return Memo{}, invalidID("memo", memoID)
	}
	var m Memo
	if err := readJSON(s.memoFile(ideaID, memoID), &m); err != nil {
		return Memo{}, notFound("memo", memoID, err)
	}
	return m, nil
}

// layout reads an idea's layout; without a file it is empty. The caller
// holds s.mu.
func (s *Store) layout(ideaID string) (Layout, error) {
	l := Layout{}
	if err := readJSON(s.layoutFile(ideaID), &l); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return l, nil
}

func (s *Store) ideaDir(id string) string  { return filepath.Join(s.dir, id) }
func (s *Store) ideaFile(id string) string { return filepath.Join(s.ideaDir(id), "idea.json") }
func (s *Store) layoutFile(id string) string {
	return filepath.Join(s.ideaDir(id), "layout.json")
}
func (s *Store) memoFile(ideaID, id string) string {
	return filepath.Join(s.ideaDir(ideaID), "memos", id+".json")
}
func (s *Store) agentFile(ideaID, id string) string {
	return filepath.Join(s.ideaDir(ideaID), "agents", id+".json")
}
func (s *Store) imageFile(ideaID, name string) string {
	return filepath.Join(s.ideaDir(ideaID), "images", name)
}
func (s *Store) attachedFile(ideaID, name string) string {
	return filepath.Join(s.ideaDir(ideaID), "files", name)
}
func (s *Store) transcriptFile(ideaID, agentID string) string {
	return filepath.Join(s.ideaDir(ideaID), "transcripts", agentID+".jsonl")
}

// unusedID returns a new ID for which path(id) does not exist yet.
func (s *Store) unusedID(path func(id string) string) (string, error) {
	for {
		id, err := newID()
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(path(id)); errors.Is(err, fs.ErrNotExist) {
			return id, nil
		}
	}
}

// newID returns 8 random lowercase hex characters.
func newID() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("new ID: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// validID reports whether id has the form newID produces, so that it is
// safe to use in a path.
func validID(id string) bool {
	if len(id) != 8 {
		return false
	}
	for _, c := range id {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// invalidID reports an ID that newID cannot have produced. Such an ID names
// nothing, so the error wraps ErrNotFound.
func invalidID(kind, id string) error {
	return fmt.Errorf("%s %q: invalid ID: %w", kind, id, ErrNotFound)
}

// archived refuses a change to the archived memo id.
func archived(id string) error {
	return fmt.Errorf("memo %s: %w", id, ErrArchived)
}

// notFound turns a missing file into an error wrapping ErrNotFound and
// passes other errors on.
func notFound(kind, id string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s %s: %w", kind, id, ErrNotFound)
	}
	return err
}

// now returns the current time in UTC without the monotonic clock reading,
// so values compare equal after a JSON round trip.
func now() time.Time { return time.Now().UTC().Round(0) }

func sortOldestFirst[T any](items []T, key func(T) (time.Time, string)) {
	slices.SortFunc(items, func(a, b T) int {
		ta, ia := key(a)
		tb, ib := key(b)
		if c := ta.Compare(tb); c != 0 {
			return c
		}
		return strings.Compare(ia, ib)
	})
}

// readAll reads every <id>.json file in dir.
func readAll[T any](dir string) ([]T, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []T{}, nil
	}
	if err != nil {
		return nil, err
	}
	items := []T{}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !validID(id) || e.IsDir() {
			continue
		}
		var v T
		if err := readJSON(filepath.Join(dir, e.Name()), &v); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, nil
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

// writeJSON writes v to path as JSON, atomically like writeFile.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return writeFile(path, append(data, '\n'))
}

// writeFile writes data to path atomically: it writes a temporary file in the
// same directory and renames it. It creates the directory if it is missing.
func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
