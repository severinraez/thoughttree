package web

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// CLI sessions are Claude CLI sessions that the user runs themselves and that
// are connected to the idea. The session bar shows them in a group of their
// own, and their tooltip the memos they touched. Their transcripts stay with
// the CLI. The settings sidebar has the keys with which they connect.

// cliView is a CLI session in the session bar and in its tooltip.
type cliView struct {
	ID, IdeaID string
	Name       string
	Dir        string // empty if unknown
	Client     string // the program and its version
	Connected  bool

	// When it connected, was last used and, if it is closed, ended, relative
	// to now and in full.
	Started, StartedTime, Used, UsedTime, Ended, EndedTime string
	// Clock is when it connected, if another session has the same name.
	Clock string
}

func newCLIView(c store.CLISession, now time.Time) cliView {
	v := cliView{
		ID: c.ID, IdeaID: c.IdeaID, Name: c.DisplayName(), Dir: c.Dir, Client: c.Client, Connected: c.Connected(),
		Started: ago(now, c.Created), StartedTime: fullTime(c.Created),
		Used: ago(now, c.LastUsed), UsedTime: fullTime(c.LastUsed),
	}
	if !v.Connected {
		v.Ended, v.EndedTime = ago(now, c.Ended), fullTime(c.Ended)
	}
	return v
}

// URL returns where the session's tooltip, and with a suffix its forms, go.
func (v cliView) URL() string { return ideaURL(v.IdeaID) + "/cli/" + url.PathEscape(v.ID) }

// Initial returns the first letter or digit of the session's name, which marks
// it in the session bar as an agent's does.
func (v cliView) Initial() string { return initial(v.Name) }

// setCLI adds the CLI sessions, which are the oldest first: those connected
// first, then the closed ones, each the latest first.
func (p *ideaPage) setCLI(sessions []store.CLISession, now time.Time) {
	names := map[string]int{}
	for _, c := range sessions {
		names[c.DisplayName()]++
	}
	for _, c := range slices.Backward(sessions) {
		v := newCLIView(c, now)
		if names[v.Name] > 1 {
			t := newEntryTime(c.Created, now)
			v.Clock = strings.TrimSpace(t.Day + " " + c.Created.Local().Format("15:04"))
		}
		if !v.Connected {
			p.ClosedCLI++
		}
		p.CLI = append(p.CLI, v)
	}
	slices.SortStableFunc(p.CLI, func(a, b cliView) int {
		rank := func(v cliView) int {
			if v.Connected {
				return 0
			}
			return 1
		}
		return cmp.Compare(rank(a), rank(b))
	})
}

// withCLI returns the agents with a record for each CLI session that holds
// what agentChip needs, so that chips can name either.
func withCLI(agents []store.AgentRecord, sessions []store.CLISession) []store.AgentRecord {
	agents = slices.Clone(agents)
	for _, c := range sessions {
		agents = append(agents, store.AgentRecord{ID: c.ID, IdeaID: c.IdeaID, Role: store.RoleCLI, Task: c.DisplayName()})
	}
	return agents
}

// cliKeyView is a key for CLI sessions in the settings.
type cliKeyView struct {
	ID, IdeaID   string
	Name         string
	Dir          string // where it was used last; empty if it was not used yet
	Created      string
	CreatedTime  string
	Sessions     int // how many sessions are connected with it
	RenameAction string
	RevokeAction string
}

func newCLIKeyViews(idea store.Idea, sessions []store.CLISession, now time.Time) []cliKeyView {
	var vs []cliKeyView
	for _, k := range slices.Backward(idea.CLIKeys) {
		action := ideaURL(idea.ID) + "/settings/cli/" + url.PathEscape(k.ID)
		v := cliKeyView{ID: k.ID, IdeaID: idea.ID, Name: k.Name, Dir: k.Dir, Created: ago(now, k.Created), CreatedTime: fullTime(k.Created),
			RenameAction: action + "/rename", RevokeAction: action + "/revoke"}
		for _, c := range sessions {
			if c.KeyID == k.ID && c.Connected() {
				v.Sessions++
			}
		}
		vs = append(vs, v)
	}
	return vs
}

// cliHead is the data for the "cli-head" template.
type cliHead struct {
	cliView
	Memos []updateView // those it changed or read
}

// cliHead renders the tooltip of a CLI session.
func (s *server) cliHead(ideaID, id string) (string, error) {
	sessions, err := s.b.CLISessions(ideaID)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(sessions, func(c store.CLISession) bool { return c.ID == id })
	if i < 0 {
		return "", fmt.Errorf("CLI session %s: %w", id, store.ErrNotFound)
	}
	memos, err := s.b.Memos(ideaID)
	if err != nil {
		return "", err
	}
	acts, err := s.b.Activities(ideaID)
	if err != nil {
		return "", err
	}
	reads, err := s.b.Reads(ideaID)
	if err != nil {
		return "", err
	}
	unread, err := s.b.Unread(ideaID)
	if err != nil {
		return "", err
	}
	now := s.now()
	v := cliHead{cliView: newCLIView(sessions[i], now)}
	v.Memos = newAgentMemos(store.AgentRecord{ID: id}, acts, readMemos(reads, id, ""), memos, nil, unread, now)
	return s.execute("cli-head", v)
}

// cliSession streams the tooltip of a CLI session until the client goes away,
// as head events like those of transcript. There is no transcript to send.
func (s *server) cliSession(w http.ResponseWriter, r *http.Request) {
	ideaID, id := r.PathValue("id"), r.PathValue("session")
	// Subscribe before reading, so that no change falls in between.
	ideaEvents, cancelIdea := s.b.Subscribe(ideaID)
	defer cancelIdea()
	events, cancel := s.b.SubscribeTranscript(ideaID, id)
	defer cancel()
	head, err := s.cliHead(ideaID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	es := newEventStream(w)
	if !es.send("head", "", head) {
		return
	}
	tick := time.NewTicker(heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-events:
		case <-ideaEvents:
		case <-tick.C: // also for the times in it
			if !es.ping() {
				return
			}
		}
		h, err := s.cliHead(ideaID, id)
		if err != nil {
			return // it was removed, or forgotten when it closed
		}
		if h != head {
			head = h
			if !es.send("head", "", head) {
				return
			}
		}
	}
}

func (s *server) renameCLI(w http.ResponseWriter, r *http.Request) {
	if err := s.b.RenameCLISession(r.PathValue("id"), r.PathValue("session"), r.FormValue("name")); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, ideaURL(r.PathValue("id")), http.StatusSeeOther)
}

// removeCLI removes a closed session, or all closed ones without {session}.
func (s *server) removeCLI(w http.ResponseWriter, r *http.Request) {
	if err := s.b.RemoveCLISession(r.PathValue("id"), r.PathValue("session")); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, ideaURL(r.PathValue("id")), http.StatusSeeOther)
}

// addCLIKey makes a key and answers with the command that connects a
// directory, as plain text. The page's script asks for it.
func (s *server) addCLIKey(w http.ResponseWriter, r *http.Request) {
	command, err := s.b.AddCLIKey(r.PathValue("id"), r.FormValue("name"))
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(command))
}

func (s *server) renameCLIKey(w http.ResponseWriter, r *http.Request) {
	if err := s.b.RenameCLIKey(r.PathValue("id"), r.PathValue("key"), r.FormValue("name")); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, ideaURL(r.PathValue("id")), http.StatusSeeOther)
}

func (s *server) revokeCLIKey(w http.ResponseWriter, r *http.Request) {
	if err := s.b.RevokeCLIKey(r.PathValue("id"), r.PathValue("key")); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, ideaURL(r.PathValue("id")), http.StatusSeeOther)
}
