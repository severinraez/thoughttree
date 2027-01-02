# Runners

A runner is a place where subagents run, and a way to start claude there.
Runners of type `host` run it on this machine; there can be several, for
example one in a sandbox and one in claude's auto mode. The one called `host`
always exists. A runner of type `ssh` runs claude elsewhere, for example in a
VM: the app copies its own binary there and starts it as `thoughttree
runner`, over one connection that it keeps open.

Runners are configured in `~/.config/thoughttree/runners.json`. It must lie
outside every repository, share and ideas directory, because the app runs
the commands it names on the host. The same goes for the `start` script.

If the file is missing when you start the app in a terminal, the app offers to
write one with a single runner, `host`, in claude's auto mode and without a
sandbox. It never changes a file that exists. It doesn't ask if `-launcher` is
given.

## Example

```json
{
  "runners": {
    "host": {
      "type": "host",
      "description": "the user's machine, in a sandbox",
      "use_for": "web research, reading docs and code",
      "claude": ["~/dev/thoughttree/scripts/nagent", "{workdir}"],
      "approve_tools": true
    },
    "host-no-sandbox-auto": {
      "type": "host",
      "description": "the user's machine without a sandbox; claude's auto mode checks risky actions",
      "use_for": "only tasks that need the user's own logins or tools, such as git push, gh or ssh",
      "claude": ["claude", "--permission-mode", "auto"],
      "approve_tools": false
    },
    "devvm": {
      "type": "ssh",
      "description": "Ubuntu VM with the code under /home/me/dev/project, devcontainers, full network",
      "use_for": "editing code, builds, tests, git, test apps",
      "claude":  ["/home/dev/.local/bin/claude", "--dangerously-skip-permissions"],
      "start":   ["~/.config/thoughttree/runners/devvm-start"],
      "stop":    ["env", "SANDBOX_NAME=my-vm", "SANDBOX_IP=192.0.2.10", "SANDBOX_MAC=52:54:00:12:34:56",
                  "~/dev/project/vm/bin/sandbox", "stop"],
      "connect": ["ssh", "-T", "-a", "-o", "BatchMode=yes", "-o", "ControlPath=none",
                  "-o", "SendEnv=CLAUDE_CODE_OAUTH_TOKEN",
                  "-o", "UserKnownHostsFile=~/.local/share/sandbox/my-vm/known_hosts",
                  "dev@192.0.2.10"]
    }
  },
  "new_idea": { "allowed": ["host"], "default": "host" },
  "vm_shares": { "dirs": ["~/dev/project"], "allow": ["~/dev/project/vm/bin/sandbox"] }
}
```

## Fields of an `ssh` runner

| Field | Meaning | If left out |
|---|---|---|
| `start` | command on the host that brings the runner up, see [The start script](#the-start-script) | required |
| `connect` | command on the host that reaches it, such as `ssh` | required |
| `stop` | command on the host that shuts it down | nothing to stop |
| `claude` | command that starts claude, on the runner | `claude` |
| `workdir` | absolute path of the directory agents work in, on the runner | the same path as the app's `-workdir` |
| `fileLinkTransform` | the URL that opens a file on the runner, see [Links to files](#links-to-files) | links can't be opened there |

- **Set `workdir` if the runner has files of its own**, for example a pod with
  its own clones. A VM that shares the host's directory under the same path
  doesn't need it. The directory must exist on the runner. `~` isn't expanded.
- claude stores sessions by working directory, so agents that exist already
  can't go on after you change `workdir`; start new ones.

## Links to files

Agents link to files by their path. `fileLinkTransform` makes the URL that
opens such a link. There is one for this machine, at the top level of
`runners.json` next to `runners`, and each `ssh` runner can have its own:

```
"fileLinkTransform": "zed://file{path}"                      at the top level
"fileLinkTransform": "zed://ssh/root@devpod{path}"   in an ssh runner
```

- `{path}` stands for the file's absolute path, percent-encoded, with line and
  column if the link has them: `/src/a.go:12:6`. It starts with a slash, so put
  none before it.
- The one at the top level opens files in Zed if you leave it out. It is not
  used for runners.
- If an idea allows a runner that has one, a menu shows when you point at a
  link to a file in a memo. There you choose where the memo's links open. Until
  you do, they open on this machine.
- A runner that shares this machine's files under the same paths needs none.
- Only links to a path are transformed. Links that have a scheme already, such
  as `https:` or `zed:`, are not.
- The app doesn't start if `{path}` is missing or there twice, or if the URL
  could run a script in the page (`javascript:`, `data:` and the like).

## Directories shared with a VM

What a VM can write, this machine should not run: otherwise an agent in the VM
can get out of it. If a VM shares directories with this machine, name them in
`vm_shares`, at the top level of `runners.json` next to `runners`:

| Field | Meaning |
|---|---|
| `dirs` | the directories on this machine that a VM can write |
| `allow` | commands in them that you accept all the same, each with its exact path |

The app then logs a warning at start for every path inside `dirs` that a
runner's `start`, `stop` or `connect`, or the `claude` command of a `host`
runner, names and that is not in `allow`. It is only a warning. Without
`vm_shares`, the app checks nothing. Paths are absolute or start with `~/`.

## Helpers and skills

Three optional fields, for runners of both types:

| Field | Meaning | If left out |
|---|---|---|
| `max_helpers` | how many helpers one agent may have running at once; 0: agents can't start helpers | 4 |
| `max_helper_depth` | 1: helpers can't start helpers. 2: they can, one level down, and so on. 0: agents can't start helpers | 1 |
| `skills` | whether agents can use the skills installed where they run (`true` or `false`) | `true` |

- Helpers are claude's own subagents, which an agent starts with the `Agent`
  tool. They run in the agent's session, on its runner and in its sandbox, and
  get no tools the agent lacks. The agent's tooltip shows them. With a 0, the
  app leaves the `Agent` tool out: claude takes no 0 for its own limits.
- Skills need the `Skill` tool. A skill with `context: fork` starts a helper by
  itself, also with `max_helpers` 0; only `"skills": false` stops that. Single
  skills can be blocked with a deny rule in the claude settings on the runner,
  such as `Skill(superpowers:brainstorming)`.
- A change applies to agents that exist already too, from their next turn after
  the app has restarted.
- With `approve_tools` `false`, the permission check looks at these two tools as
  well. Note that a skill can name tools (`allowed-tools`) that then run without
  the check.

## Runners on this machine (type `host`)

- `claude` is the command that starts claude, before the app's own arguments.
  A leading `~/` is expanded, and `{workdir}` stands for the app's `-workdir`.
  The program must be an absolute path or a name on the PATH; the app doesn't
  start if it is missing.
- **Whether there is a sandbox is up to this command.** The app logs at start
  how each of these runners starts claude.
- `approve_tools` says whether the built-in tools an agent is given run
  without a permission check:
  - `true` for a sandbox without auto mode. Nobody can answer claude's
    questions, so tools that aren't approved are refused.
  - `false`, the default, for auto mode. Otherwise Write and Edit outside the
    working directory skip its check, even for `autoMode.hard_deny`.
- With `false`, the read-only directories (`-read-dir`) are only named in the
  agent's prompt, not passed as `--add-dir`: auto mode doesn't check Write and
  Edit in such directories.
- **`host` without `claude`** is started with the app's `-launcher` (by default
  `scripts/nagent`, looked up in the directory you start the app in), with the
  tools approved. With `claude`, `-launcher` is not used. Other runners of this
  type need `claude`.
- Auto mode inside the sandbox: `"claude": ["~/dev/thoughttree/scripts/nagent",
  "{workdir}", "--permission-mode", "auto"]` with `"approve_tools": false`.
- The control agent always runs plain claude, whatever `host` says.
- Under `./nthoughttree` the app can't read `runners.json`, so there is only
  `host`, in the sandbox around the app.

**An agent on `host-no-sandbox-auto` has your full rights,** limited only by a
model's judgement. Allow it only in ideas that need it, leave it out of
`new_idea`, and don't use it for web research. Put what must never happen into
`autoMode.hard_deny` or `permissions.deny` in your claude settings, for
example touching `~/.config/thoughttree` and `~/ideas`. Keep `"$defaults"` in
the `hard_deny` list, or claude's built-in rules in it are lost. `autoMode`
rules must be in `~/.claude/settings.json`: claude ignores them in a project's
settings, and a `--settings` in the runner's `claude` command is replaced by
the app's own.

### Images and files

Agents upload images and files, and download files, with `curl`, which must be
installed on the runner. The app gives them the whole command. Its URL starts
with the same address as the app's tools, so it needs no setup of its own.

### Blocked actions

When claude's permission check refuses an action, the action doesn't run and
nobody is asked. The agent then has a `!` in the agent bar, and its tooltip
lists the actions that were blocked in its last turn, with the reason. The
control agent is told too, and that the decision is yours. To allow an action,
write an input that names it exactly; `hard_deny` rules can't be lifted that
way. This works on every runner.

## The devvm runner

- `claude` is an **absolute path**: the remote command runs in a non-login
  shell, and in my-vm `~/.local/bin` is on the PATH only through
  `~/.profile`. The runner doesn't change the PATH.
- `stop` calls `bin/sandbox` from the share. That is an accepted VM→host
  path, listed in `allow`, see [Directories shared with a VM](#directories-shared-with-a-vm).

- `SANDBOX_NAME`, `SANDBOX_IP` and `SANDBOX_MAC` tell `bin/sandbox` which VM
  to act on; `stop` and the start script must name the same one. Without
  them it uses its own default name, which in some versions is another VM
  (`sandbox: no domain dev-sandbox`), and gives other names another address.

## Lifecycle

```mermaid
stateDiagram-v2
  [*] --> stopped
  stopped --> starting: first spawn
  error --> starting: next spawn
  starting --> connected: start ok, connect ok, hello
  starting --> error: start or connect failed
  starting --> stopped: Stop / app exit
  connected --> stopped: connection dropped (running agents fail)
  connected --> stopped: Stop / app exit
```

1. **Start.** On the first spawn the app runs `start <binary> <hash>`
   (timeout 120 s). `<binary>` is the running app's executable
   (`/proc/<pid>/exe`, so a rebuild meanwhile doesn't matter), `<hash>` the
   first 16 hex digits of its SHA-256. The script must leave the binary at
   `~/.cache/thoughttree/runner-<hash>` on the runner and exit 0. A line
   `started` on its stdout means it started the machine; everything else
   goes to the app log.
2. **Connect.** The app runs `connect` with
   `-o ExitOnForwardFailure=yes -R 127.0.0.1:<port>:127.0.0.1:<agents port>
   '~/.cache/thoughttree/runner-<hash> runner'` appended (ssh accepts
   options after the destination), and waits up to 60 s for the runner's
   hello. The connect process gets its own process group and is signalled
   when the app dies. Its stderr goes to the app log.

   `<port>` is the app's port (`-addr`). `<agents port>` is a second one,
   which the app opens at start if there are `ssh` runners. It serves only
   `/mcp`, which needs an agent's token, and the one-time links for files
   below it, **not the web UI**, which has no login: every program on the
   runner can connect to the tunnel, and maybe others too (Tailscale in a pod
   passes on ports that listen on `127.0.0.1`).
3. **Check.** Before every turn of an agent, the runner opens an MCP session
   at the address and with the token that claude will get, and closes it
   again. It tries three times, up to 10 s each. If that fails, claude is not
   started and the agent fails: without the app's tools it could neither read
   nor write memos.
4. **Drop.** If the connection ends, running agents on the runner fail, the
   runner goes back to *stopped*, and the next spawn runs `start` and
   `connect` again. The agents' error says `connection to the runner lost`,
   also when the runner was told to stop and interrupted claude itself
   (`the runner was stopped`).
5. **Stop.** At app exit the app closes the connection (the runner
   interrupts its claude processes) and runs `stop`, but only if a `start`
   in this app session printed `started`: a VM you started yourself keeps
   running. The *Stop runner* button does the same, but always runs `stop`,
   since you press it on purpose. At app exit all runners are closed at the
   same time.

   `connect` must end when the runner does. If it is still there 5 s later,
   the app logs that and kills its process group. While claude is still
   running there, which only *Stop runner* can meet, the runner first gets up
   to 35 s to interrupt it.

Errors the app shows:

| Situation | Error |
|---|---|
| `start` exits non-zero | `runner devvm: start: exit status N: <last stderr lines>` |
| `start` takes too long | `runner devvm: start: did not finish within 2m0s` (its process group is killed) |
| the app's port is taken in the VM | `runner devvm: connect: port P in use in the VM: free it, then spawn again` |
| ssh fails | `runner devvm: connect: exit status 255: <ssh's message>` |
| agents on the runner can't reach the app | `runner devvm: claude was not started, because it would have no memo tools: no connection to the MCP server: <what the runner got>` |
| no hello | `runner devvm: connect: no answer from the runner within 1m0s` |

## The start script

`~/.config/thoughttree/runners/devvm-start`, executable, outside every share:

```sh
#!/bin/sh
# devvm-start <binary> <hash>: VM up, ssh ready, runner binary in place.
# stdout carries only "started"; everything else goes to stderr.
set -eu
bin=$1 hash=$2
vm=my-vm host=dev@192.0.2.10
export SANDBOX_NAME=$vm SANDBOX_IP=192.0.2.10 SANDBOX_MAC=52:54:00:12:34:56
ssh="ssh -o BatchMode=yes -o ControlPath=none -o UserKnownHostsFile=$HOME/.local/share/sandbox/$vm/known_hosts"

was=$(LC_ALL=C virsh -c qemu:///system domstate $vm 2>/dev/null || echo unknown)
~/dev/project/vm/bin/sandbox start >&2   # starts the VM if needed, waits for ssh
if [ "$was" = "shut off" ]; then echo started; fi   # the app may run stop at exit

dir=.cache/thoughttree dst=.cache/thoughttree/runner-$hash
$ssh $host "test -x $dst" || gzip -c "$bin" | $ssh $host \
  "mkdir -p $dir && gunzip > $dst.tmp && chmod +x $dst.tmp && mv $dst.tmp $dst"

# Keep the current binary and the two before it; the VM disk is tight.
$ssh $host "touch $dst && ls -t $dir/runner-* | tail -n +4 | xargs -r rm -f" >&2
```

- `bin/sandbox start` is idempotent and prints progress on stdout, hence
  `>&2`.
- `LC_ALL=C`: virsh translates its states (`laufend` for `running`).
- The script says `started` only if the VM was certainly off. When in doubt
  the app then leaves the VM running, rather than shutting down one you
  started.
- Deleting an older binary that still runs is harmless on Linux.
- For another kind of runner (Lima, Docker) only this script and `connect`
  change.

## Trying it without a VM

`connect` can be any command that runs the remote command somewhere. For a
local test runner, a fake ssh that drops the options and runs the command
with a separate `HOME` is enough; `remote/executor_test.go` does that.
