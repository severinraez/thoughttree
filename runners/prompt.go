package runners

import (
	"fmt"
	"slices"
	"strings"
)

// PromptSection is the part of the control agent's prompt that names the
// runners an idea allows: the default first, then the others in the order
// of Runners. Names that are not configured are left out, since they cannot
// be chosen; if that leaves out the default, the section names none. It
// returns "" if none of the allowed runners is configured.
func (c *Config) PromptSection(allowed []string, def string) string {
	var list []*Runner
	r, hasDefault := c.Get(def)
	hasDefault = hasDefault && slices.Contains(allowed, def)
	if hasDefault {
		list = append(list, r)
	}
	for _, r := range c.runners {
		if r.Name != def && slices.Contains(allowed, r.Name) {
			list = append(list, r)
		}
	}
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("**Runners.** Every subagent runs on a runner; pass `runner` to `spawn_agent`")
	if hasDefault {
		fmt.Fprintf(&b, ", otherwise `%s` is used", def)
	}
	b.WriteString(".\n")
	for _, r := range list {
		fmt.Fprintf(&b, "- `%s`", r.Name)
		if hasDefault && r.Name == def {
			b.WriteString(" (default)")
		}
		var about []string
		if d := sentence(r.Description); d != "" {
			about = append(about, d)
		}
		if u := sentence(r.UseFor); u != "" {
			about = append(about, "For: "+u)
		}
		if len(about) > 0 {
			b.WriteString(": " + strings.Join(about, " "))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// sentence trims s and ends it with a full stop unless it ends in
// punctuation already.
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s[len(s)-1:], ".!?") {
		return s
	}
	return s + "."
}
