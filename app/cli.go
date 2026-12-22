package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// CLI sessions are Claude CLI sessions that the user runs themselves, for
// example in an IDE. They connect to the MCP server with a key that the user
// made for an idea, and can then read and change its memos. The app shows that
// they exist and which memos they touched, but knows nothing else of them: it
// does not start or stop them, and they are not in App.agents.
//
// A session is known by its connection only. If that is lost, for example
// because the app restarts, the session comes back as a new one.

// CLIServerName is the name under which the user's claude knows the app's MCP
// server. It differs from the one the app's own agents use.
const CLIServerName = "thoughttree-cli"

// cliKeyPrefix starts every key, so that it is recognized as one.
const cliKeyPrefix = "ttcli_"

// cliSessions is the app's state of the CLI sessions, guarded by App.mu. The
// zero value is ready for use.
type cliSessions struct {
	keys map[string]cliKey      // hash of the key → what it is for
	open map[string]*cliSession // ideaID/session ID → those that are connected
}

type cliKey struct{ ideaID, id string }

type cliSession struct {
	rec   store.CLISession
	close func() // ends the connection; must not be called with App.mu held
}

func hashCLIKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// restoreCLILocked loads the idea's keys. Sessions that were connected when
// the previous process ended have lost their connection.
func (a *App) restoreCLILocked(idea store.Idea) error {
	for _, k := range idea.CLIKeys {
		a.setCLIKeyLocked(k.Hash, cliKey{idea.ID, k.ID})
	}
	recs, err := a.st.CLISessions(idea.ID)
	if err != nil {
		return err
	}
	for _, rec := range recs {
		if rec.Connected() {
			a.endCLILocked(rec, rec.LastUsed)
		}
	}
	return nil
}

func (a *App) setCLIKeyLocked(hash string, k cliKey) {
	if a.cli.keys == nil {
		a.cli.keys = make(map[string]cliKey)
	}
	a.cli.keys[hash] = k
}

// cliCallerLocked returns the caller that a CLI key stands for.
func (a *App) cliCallerLocked(key string) (Caller, bool) {
	if !strings.HasPrefix(key, cliKeyPrefix) {
		return Caller{}, false
	}
	k, ok := a.cli.keys[hashCLIKey(key)]
	if !ok {
		return Caller{}, false
	}
	return Caller{IdeaID: k.ideaID, Role: store.RoleCLI, CLIKey: k.id}, true
}

// AddCLIKey makes a key for CLI sessions and returns the command with which
// the user connects a directory. The key is in it, and is not shown again.
// Without a name it returns store.ErrCLIKeyName.
func (a *App) AddCLIKey(ideaID, name string) (command string, err error) {
	key := cliKeyPrefix + rand.Text()
	hash := hashCLIKey(key)
	a.mu.Lock()
	defer a.mu.Unlock()
	k, err := a.st.AddCLIKey(ideaID, cliName(name), hash)
	if err != nil {
		return "", fmt.Errorf("app: add CLI key: %w", err)
	}
	a.setCLIKeyLocked(hash, cliKey{ideaID, k.ID})
	a.events.publish(ideaID)
	return fmt.Sprintf("claude mcp add --transport http --scope local %s \\\n  %s \\\n  --header \"Authorization: Bearer %s\"", CLIServerName, a.opts.MCPURL, key), nil
}

// cliName returns the name a user gave a key or a session in the form in which
// it is stored.
func cliName(name string) string {
	name = oneLine(name)
	if r := []rune(name); len(r) > 60 {
		name = strings.TrimSpace(string(r[:60]))
	}
	return name
}

// RenameCLIKey gives a key another name, which must not be empty. Its
// sessions, also closed ones, go by it unless they have a name of their own.
func (a *App) RenameCLIKey(ideaID, keyID, name string) error {
	name = cliName(name)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.st.RenameCLIKey(ideaID, keyID, name); err != nil {
		return fmt.Errorf("app: rename CLI key: %w", err)
	}
	recs, err := a.st.CLISessions(ideaID)
	if err != nil {
		return fmt.Errorf("app: rename CLI key: %w", err)
	}
	for _, rec := range recs {
		if rec.KeyID != keyID {
			continue
		}
		rec.KeyName = name
		if _, err := a.st.SaveCLISession(rec); err != nil {
			return fmt.Errorf("app: rename CLI key: %w", err)
		}
		if s, ok := a.cli.open[key(ideaID, rec.ID)]; ok {
			s.rec = rec
		}
	}
	a.events.publish(ideaID)
	return nil
}

// RevokeCLIKey removes a key. The sessions that connected with it lose their
// connection.
func (a *App) RevokeCLIKey(ideaID, keyID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.st.RemoveCLIKey(ideaID, keyID); err != nil {
		return fmt.Errorf("app: revoke CLI key: %w", err)
	}
	for hash, k := range a.cli.keys {
		if k == (cliKey{ideaID, keyID}) {
			delete(a.cli.keys, hash)
		}
	}
	for _, s := range a.cli.open {
		if s.rec.IdeaID == ideaID && s.rec.KeyID == keyID {
			go s.close() // which calls EndCLISession
		}
	}
	a.events.publish(ideaID)
	return nil
}

// OpenCLISession notes that a CLI session connected with c's key and returns
// c with the session's ID. client is the program and its version. end closes
// the connection; the app calls it in a goroutine of its own when the key is
// revoked.
func (a *App) OpenCLISession(c Caller, client string, end func()) (Caller, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return c, errClosed
	}
	if !a.hasCLIKeyLocked(c) {
		return c, errors.New("the key was revoked")
	}
	idea, err := a.st.Idea(c.IdeaID)
	if err != nil {
		return c, fmt.Errorf("app: open CLI session: %w", err)
	}
	keyName := ""
	if i := slices.IndexFunc(idea.CLIKeys, func(k store.CLIKey) bool { return k.ID == c.CLIKey }); i >= 0 {
		keyName = idea.CLIKeys[i].Name
	}
	rec, err := a.st.SaveCLISession(store.CLISession{IdeaID: c.IdeaID, KeyID: c.CLIKey, KeyName: keyName, Client: client})
	if err != nil {
		return c, fmt.Errorf("app: open CLI session: %w", err)
	}
	if a.cli.open == nil {
		a.cli.open = make(map[string]*cliSession)
	}
	a.cli.open[key(c.IdeaID, rec.ID)] = &cliSession{rec: rec, close: end}
	a.events.publish(c.IdeaID)
	c.AgentID = rec.ID
	return c, nil
}

func (a *App) hasCLIKeyLocked(c Caller) bool {
	for _, k := range a.cli.keys {
		if k == (cliKey{c.IdeaID, c.CLIKey}) {
			return true
		}
	}
	return false
}

// SetCLIDir notes the directory a connected session runs in.
func (a *App) SetCLIDir(c Caller, dir string) {
	a.changeCLI(c, true, func(rec *store.CLISession) { rec.Dir = dir })
	if err := a.st.SetCLIKeyDir(c.IdeaID, c.CLIKey, dir); err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("app: note directory of CLI key %s: %v", c.CLIKey, err)
	}
	a.events.publish(c.IdeaID)
}

// UseCLISession notes that a connected session called a tool.
func (a *App) UseCLISession(c Caller) {
	a.changeCLI(c, false, func(rec *store.CLISession) { rec.LastUsed = time.Now().UTC().Round(0) })
}

// changeCLI changes the record of a connected session. The page is told only
// if onPage is set, those who look at the session always. A failure is
// logged: the session can go on without it.
func (a *App) changeCLI(c Caller, onPage bool, change func(*store.CLISession)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.cli.open[key(c.IdeaID, c.AgentID)]
	if !ok {
		return
	}
	change(&s.rec)
	if _, err := a.st.SaveCLISession(s.rec); err != nil {
		log.Printf("app: save CLI session %s: %v", c.AgentID, err)
	}
	a.transcripts.events.publish(key(c.IdeaID, c.AgentID))
	if onPage {
		a.events.publish(c.IdeaID)
	}
}

// EndCLISession notes that a session's connection ended. A session that
// touched no memo is forgotten. While the app is stopping it does nothing: the
// next start sees to it.
func (a *App) EndCLISession(c Caller) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.cli.open[key(c.IdeaID, c.AgentID)]
	if !ok || a.closed {
		return
	}
	delete(a.cli.open, key(c.IdeaID, c.AgentID))
	a.endCLILocked(s.rec, time.Now().UTC().Round(0))
	a.events.publish(c.IdeaID)
}

// endCLILocked stores that a session ended, or removes it if it touched no
// memo.
func (a *App) endCLILocked(rec store.CLISession, at time.Time) {
	touched, err := a.touchedMemo(rec.IdeaID, rec.ID)
	if err == nil && !touched {
		err = a.st.RemoveCLISession(rec.IdeaID, rec.ID)
	} else if err == nil {
		rec.Ended = at
		_, err = a.st.SaveCLISession(rec)
	}
	if err != nil {
		log.Printf("app: end CLI session %s: %v", rec.ID, err)
	}
}

// touchedMemo reports whether an agent changed or read a memo.
func (a *App) touchedMemo(ideaID, agentID string) (bool, error) {
	acts, err := a.st.Activities(ideaID)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(acts, func(act store.Activity) bool { return act.AgentID == agentID }) {
		return true, nil
	}
	reads, err := a.st.Reads(ideaID)
	return slices.ContainsFunc(reads, func(r store.MemoRead) bool { return r.AgentID == agentID }), err
}

// CLISessions returns the idea's CLI sessions, the oldest first: those that
// are connected, and closed ones that touched a memo.
func (a *App) CLISessions(ideaID string) ([]store.CLISession, error) { return a.st.CLISessions(ideaID) }

// RenameCLISession gives a session a name; an empty one brings back that of
// its key.
func (a *App) RenameCLISession(ideaID, id, name string) error {
	name = cliName(name)
	a.mu.Lock()
	defer a.mu.Unlock()
	rec, err := a.cliRecLocked(ideaID, id)
	if err != nil {
		return err
	}
	rec.Name = name
	if _, err := a.st.SaveCLISession(rec); err != nil {
		return fmt.Errorf("app: rename CLI session: %w", err)
	}
	if s, ok := a.cli.open[key(ideaID, id)]; ok {
		s.rec = rec
	}
	a.events.publish(ideaID)
	return nil
}

// RemoveCLISession removes a closed session from the list, or all closed ones
// if id is empty. Their changes to memos stay.
func (a *App) RemoveCLISession(ideaID, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	var ids []string
	if id != "" {
		rec, err := a.cliRecLocked(ideaID, id)
		if err != nil {
			return err
		}
		if rec.Connected() {
			return fmt.Errorf("app: remove CLI session %s: it is connected", id)
		}
		ids = []string{id}
	} else {
		recs, err := a.st.CLISessions(ideaID)
		if err != nil {
			return err
		}
		for _, rec := range recs {
			if !rec.Connected() {
				ids = append(ids, rec.ID)
			}
		}
	}
	for _, id := range ids {
		if err := a.st.RemoveCLISession(ideaID, id); err != nil {
			return fmt.Errorf("app: remove CLI session: %w", err)
		}
	}
	a.events.publish(ideaID)
	return nil
}

func (a *App) cliRecLocked(ideaID, id string) (store.CLISession, error) {
	recs, err := a.st.CLISessions(ideaID)
	if err != nil {
		return store.CLISession{}, err
	}
	i := slices.IndexFunc(recs, func(r store.CLISession) bool { return r.ID == id })
	if i < 0 {
		return store.CLISession{}, fmt.Errorf("app: CLI session %s: %w", id, store.ErrNotFound)
	}
	return recs[i], nil
}

// cliNoteLocked tells a control agent which memos the user's CLI sessions
// changed since a control agent of the idea was last told, to be put after a
// message. It is empty if there are none. They count as told from now on.
func (a *App) cliNoteLocked(ideaID string) string {
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		log.Printf("app: changes by CLI sessions: %v", err)
		return ""
	}
	acts, err := a.st.Activities(ideaID)
	if err != nil {
		log.Printf("app: changes by CLI sessions: %v", err)
		return ""
	}
	told := idea.CLIToldAt
	created := map[string]bool{}
	var ids []string // in the order they were first changed
	for _, act := range acts {
		if act.Role != store.RoleCLI || !act.Time.After(idea.CLIToldAt) {
			continue
		}
		told = later(told, act.Time)
		created[act.MemoID] = created[act.MemoID] || act.Kind == store.ActivityCreated
		if !slices.Contains(ids, act.MemoID) {
			ids = append(ids, act.MemoID)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	if err := a.st.SetCLIToldAt(ideaID, told); err != nil {
		log.Printf("app: changes by CLI sessions: %v", err)
	}
	var b strings.Builder
	b.WriteString("\n\n[note from the app: CLI sessions]\nClaude CLI sessions that the user runs themselves changed these memos since your last message:")
	for _, id := range ids {
		verb := "updated"
		if created[id] {
			verb = "created"
		}
		title := ""
		if m, err := a.st.Memo(ideaID, id); err == nil {
			title = fmt.Sprintf(" %q", m.DisplayTitle())
		}
		fmt.Fprintf(&b, "\n- %s %s%s", verb, id, title)
	}
	b.WriteString("\nThey are not your agents, and you cannot message them. The user knows of the changes; read a memo again before you rely on what it said.")
	return b.String()
}
