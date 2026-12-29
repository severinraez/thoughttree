package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// Helpers, which agents start inside their session, have no circle in the
// session bar. The tooltip of their agent shows them: in a bar at its bottom,
// and as cards in the transcript where the agent started them. A click on
// either shows the helper's own transcript in the same tooltip.

// helperView is a helper in its agent's tooltip.
type helperView struct {
	agentView // for the circle and the status

	ToolID    string // the call that started it
	URL       string // of its transcript
	Type      string // for example "general-purpose"
	ToolCalls int
	Selected  bool // its transcript is shown
}

// Calls says how many tool calls it made.
func (h helperView) Calls() string {
	if h.ToolCalls == 1 {
		return "1 call"
	}
	return fmt.Sprintf("%d calls", h.ToolCalls)
}

func newHelperView(ideaID string, h store.HelperRecord, budget int) helperView {
	return helperView{
		agentView: agentView{ID: h.ID, Task: h.Task, Status: h.Status, UsedModel: h.UsedModel, Context: gauge{Used: h.Context, Budget: budget}},
		ToolID:    h.ToolID, URL: transcriptURL(ideaID, h.AgentID, h.ID), Type: h.Type, ToolCalls: h.ToolCalls,
	}
}

// transcriptURL returns the URL of the transcript of an agent, or of its
// helper if that is not empty.
func transcriptURL(ideaID, agentID, helperID string) string {
	u := ideaURL(ideaID) + "/agents/" + url.PathEscape(agentID)
	if helperID != "" {
		u += "/helpers/" + url.PathEscape(helperID)
	}
	return u + "/transcript"
}

// helpersView is the data for the "helpers" template: the bar and the cards.
type helpersView struct {
	Agent    agentView
	AgentURL string
	Helpers  []helperView // the running ones first, then the oldest first
	Selected bool         // a helper's transcript is shown, not the agent's
}

// sessionHelpers renders the helpers of an agent; empty if it has none.
// selected is the helper whose transcript is shown, if any.
func (s *server) sessionHelpers(ideaID, agentID, selected string) (string, error) {
	hs, err := s.b.Helpers(ideaID, agentID)
	if err != nil || len(hs) == 0 {
		return "", err
	}
	agent, err := s.agent(ideaID, agentID)
	if err != nil {
		return "", err
	}
	v := helpersView{Agent: newAgentView(agent, s.b.ContextBudget(agent.Role)), AgentURL: transcriptURL(ideaID, agentID, ""), Selected: selected != ""}
	if rs, err := s.b.IdeaRunnerStates(ideaID); err == nil {
		v.Agent.colour(rs)
	}
	for _, h := range hs {
		hv := newHelperView(ideaID, h, s.b.ContextBudget(store.RoleSubagent))
		hv.Selected = h.ID == selected
		v.Helpers = append(v.Helpers, hv)
	}
	rank := func(h helperView) int {
		if h.Status == store.StatusRunning {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(v.Helpers, func(a, b helperView) int { return rank(a) - rank(b) })
	html, err := s.execute("helpers", v)
	return strings.TrimSpace(html), err
}

// helperHead is the data for the "helper-head" template.
type helperHead struct {
	Helper   helperView
	Agent    store.AgentRecord
	AgentURL string
	StopURL  string       // empty if it cannot be stopped
	Memos    []updateView // those it changed or read
}

// helperHead renders the top of a helper's transcript; read are the IDs of the
// memos it read, in the order it first read them.
func (s *server) helperHead(ideaID, agentID, helperID string, read []string) (string, error) {
	hs, err := s.b.Helpers(ideaID, agentID)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(hs, func(h store.HelperRecord) bool { return h.ID == helperID })
	if i < 0 {
		return "", fmt.Errorf("helper %s: %w", helperID, store.ErrNotFound)
	}
	agent, err := s.agent(ideaID, agentID)
	if err != nil {
		return "", err
	}
	v := helperHead{Helper: newHelperView(ideaID, hs[i], s.b.ContextBudget(store.RoleSubagent)), Agent: agent, AgentURL: transcriptURL(ideaID, agentID, "")}
	if hs[i].Status == store.StatusRunning {
		v.StopURL = strings.TrimSuffix(v.Helper.URL, "/transcript") + "/stop"
	}
	memos, err := s.b.CanvasMemos(ideaID)
	if err != nil {
		return "", err
	}
	acts, err := s.b.Activities(ideaID)
	if err != nil {
		return "", err
	}
	unread, err := s.b.Unread(ideaID)
	if err != nil {
		return "", err
	}
	v.Memos = newHelperMemos(hs[i], acts, read, memos, []store.AgentRecord{agent}, unread, s.now())
	return s.execute("helper-head", v)
}

// newHelperMemos is newAgentMemos for a helper. The agent memos it changed are
// not among acts, so its record tells of them.
func newHelperMemos(h store.HelperRecord, acts []store.Activity, read []string, memos []store.Memo, agents []store.AgentRecord, unread store.Unread, now time.Time) []updateView {
	as := store.AgentRecord{ID: h.AgentID}
	for _, ch := range h.Changes {
		if slices.ContainsFunc(memos, func(m store.Memo) bool { return m.ID == ch.MemoID && m.AgentMemo() }) {
			as.AgentMemos = append(as.AgentMemos, ch.MemoID)
		}
	}
	var own []store.Activity
	for _, a := range acts {
		if a.AgentID == h.AgentID && a.Helper == h.ID {
			own = append(own, a)
		}
	}
	return newAgentMemos(as, own, read, memos, agents, unread, now)
}

// agent returns the record of an agent of the idea.
func (s *server) agent(ideaID, agentID string) (store.AgentRecord, error) {
	agents, err := s.b.Agents(ideaID)
	if err != nil {
		return store.AgentRecord{}, err
	}
	i := slices.IndexFunc(agents, func(a store.AgentRecord) bool { return a.ID == agentID })
	if i < 0 {
		return store.AgentRecord{}, fmt.Errorf("agent %s: %w", agentID, store.ErrNotFound)
	}
	return agents[i], nil
}

// stopHelper stops a helper for the user. The page's script sends it.
func (s *server) stopHelper(w http.ResponseWriter, r *http.Request) {
	if err := s.b.StopHelper(r.PathValue("id"), r.PathValue("agent"), r.PathValue("helper")); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, ideaURL(r.PathValue("id")), http.StatusSeeOther)
}
