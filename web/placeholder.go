package web

import (
	"slices"

	"github.com/severinraez/thoughttree/store"
)

// setPlaceholders says of the memos that are still empty whether their agents
// are suspended, and, while there are any, which inputs they have read. It needs
// the starters, and which memos are worked on.
func (p *ideaPage) setPlaceholders(r replies) {
	for i := range p.Memos {
		m := &p.Memos[i]
		if !m.Placeholder {
			continue
		}
		var ins []*inputView
		for j := range m.Starters {
			ins = append(ins, &m.Starters[j].inputView)
		}
		for j := range m.Inputs {
			ins = append(ins, &m.Inputs[j])
		}
		m.Paused = !m.Working && slices.ContainsFunc(r.agents, func(a store.AgentRecord) bool {
			return a.Status == store.StatusSuspended &&
				(slices.ContainsFunc(ins, func(in *inputView) bool { return a.Has(in.ID) }) ||
					slices.ContainsFunc(a.OpenMessages(), func(msg store.Message) bool { return msg.ResultMemo == m.ID }))
		})
		if !m.Working && !m.Paused {
			continue
		}
		for _, in := range ins {
			in.Read = "not read yet"
			if r.read(in.ID) {
				in.Read = "read"
			}
		}
	}
}
