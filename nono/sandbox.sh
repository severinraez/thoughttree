# Sourced by nclaude and nthoughttree, so that both get the same sandbox: one
# scoped to this repository, with the profile nono/claude.json.
#
# Sets repo (this checkout), args (the options for "nono run") and read_dirs
# (extra read-only directories, see nono/read-dirs.sh), exports TMPDIR and
# PATH, and changes to the repository.

repo=$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/.." && pwd)

args=(
	--profile "$repo/nono/claude.json"
	--workdir "$repo"
	--allow "$repo"
)

# In a git worktree the repository metadata lives in the main checkout.
common=$(git -C "$repo" rev-parse --path-format=absolute --git-common-dir)
case "$common" in
"$repo"/*) ;;
*)
	args+=(--allow "$common")
	# Worktrees share the main checkout's build tools (scripts/tailwindcss,
	# scripts/tsc). Created here because nono can only grant paths that exist.
	tools="$(dirname "$common")/.tools"
	mkdir -p "$tools"
	args+=(--allow "$tools")
	;;
esac

# Port pool for the webserver: nono can only open fixed ports, so the server
# must listen on one of 8080-8089 (a range, so worktrees can run side by side).
# The default policy (auto) adds a seccomp network filter that denies these
# ports anyway once domain filtering is on; Landlock alone honors them and
# still blocks direct egress.
args+=(--sandbox-policy landlock)
for port in $(seq 8080 8089); do
	args+=(--open-port "$port")
done

# Persistent home for worktrees Claude creates, next to the main checkout.
trees="$(dirname "$(dirname "$common")")/claude-trees"
mkdir -p "$trees"
args+=(--allow "$trees")

# Ideas directory, so the app can run in the sandbox with `-ideas ~/ideas`.
# Created here because nono can only grant paths that exist.
ideas="$HOME/ideas"
mkdir -p "$ideas"
args+=(--allow "$ideas")

# Extra read-only directories from ~/.config/thoughttree/read-dirs.
source "$repo/nono/read-dirs.sh"
read_dirs

# Private temp dir: the host /tmp is only writable, not readable, in the sandbox.
export TMPDIR="/tmp/nclaude-$(id -u)"
mkdir -p -m 700 "$TMPDIR"
args+=(--allow "$TMPDIR")

cd "$repo"

# Put the toolchain go.mod selects first in PATH: a version manager's shim
# (mise) cannot read its config in the sandbox, which breaks go and gopls.
goroot=$(go env GOROOT)
export PATH="$goroot/bin:$PATH"
