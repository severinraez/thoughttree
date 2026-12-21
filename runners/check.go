package runners

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ShareCheck names the host directories that a VM can write (its shares) and
// the few commands under them that may still be run on the host. See
// 8041768e: the host must not run what a VM can rewrite, and the accepted
// exceptions should stay visible.
type ShareCheck struct {
	Shares []string // absolute, or starting with ~/
	Allow  []string // exact paths of accepted commands under a share
}

// MeltShares is the check for the setup the runners were designed for:
// ~/dev/melt is dev-vm's read-write share, and dev-vm's bin/sandbox, which
// the devvm runner's start script and stop command run, is the one accepted
// exception (decision d308238b on e114f87f).
var MeltShares = ShareCheck{
	Shares: []string{"~/dev/melt"},
	Allow:  []string{"~/dev/melt/dev-vm/bin/sandbox"},
}

// Warnings lists every argument of a runner's start, stop or connect command,
// and of a host runner's claude command, that is a path inside one of the
// shares and not on the allow list, as messages for the log. An ssh runner's
// claude command runs there, not on the host, so it isn't checked. home is
// what ~ stands for in sc.
func (c *Config) Warnings(sc ShareCheck, home string) []string {
	shares := make([]string, len(sc.Shares))
	for i, s := range sc.Shares {
		shares[i] = filepath.Clean(expand(s, home))
	}
	allow := map[string]bool{}
	for _, a := range sc.Allow {
		allow[filepath.Clean(expand(a, home))] = true
	}
	var out []string
	for _, r := range c.runners {
		var claude []string
		if r.Type == TypeHost {
			claude = r.Claude
		}
		for _, cmd := range []struct {
			name string
			args []string
		}{{"start", r.Start}, {"stop", r.Stop}, {"connect", r.Connect}, {"claude", claude}} {
			for _, a := range cmd.args {
				p := pathOf(a)
				if p == "" || allow[p] {
					continue
				}
				for _, s := range shares {
					if p == s || strings.HasPrefix(p, s+string(filepath.Separator)) {
						out = append(out, fmt.Sprintf("runner %q: %s runs %s, which is inside the share %s that a VM can write; the host should not run files from it", r.Name, cmd.name, p, s))
						break
					}
				}
			}
		}
	}
	return out
}

// pathOf returns the absolute path in an argument, either the argument
// itself or the value of an option such as -oFile=/x, cleaned. It returns ""
// if there is none.
func pathOf(arg string) string {
	if filepath.IsAbs(arg) {
		return filepath.Clean(arg)
	}
	if _, v, ok := strings.Cut(arg, "="); ok && filepath.IsAbs(v) {
		return filepath.Clean(v)
	}
	return ""
}
