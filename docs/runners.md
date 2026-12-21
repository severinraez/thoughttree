# Runners

A runner is a place where subagents run. `host` is built in: claude runs on
this machine, as it always has. A runner of type `ssh` runs claude
elsewhere, for example in a VM: the app copies its own binary there and
starts it as `thoughttree runner`, over one connection that it keeps open.

Runners are configured in `~/.config/thoughttree/runners.json`. It must lie
outside every repository, share and ideas directory, because the app runs
the commands it names on the host. The same goes for the `start` script.

## The devvm runner

```json
{
  "runners": {
    "host": { "type": "host", "description": "the user's machine, in its sandbox", "use_for": "web research, reading docs and code" },
    "devvm": {
      "type": "ssh",
      "description": "Ubuntu VM with the code under /home/srz/dev/melt, devcontainers, full network",
      "use_for": "editing code, builds, tests, git, test apps",
      "claude":  ["/home/dev/.local/bin/claude", "--dangerously-skip-permissions"],
      "start":   ["~/.config/thoughttree/runners/devvm-start"],
      "stop":    ["env", "SANDBOX_NAME=dev-vm", "SANDBOX_IP=192.168.100.2", "SANDBOX_MAC=52:54:00:00:02:01",
                  "~/dev/melt/dev-vm/bin/sandbox", "stop"],
      "connect": ["ssh", "-T", "-a", "-o", "BatchMode=yes", "-o", "ControlPath=none",
                  "-o", "SendEnv=CLAUDE_CODE_OAUTH_TOKEN",
                  "-o", "UserKnownHostsFile=~/.local/share/melt-sandbox/dev-vm/known_hosts",
                  "dev@192.168.100.2"]
    }
  },
  "new_idea": { "allowed": ["host"], "default": "host" }
}
```

- `claude` is an **absolute path**: the remote command runs in a non-login
  shell, and in dev-vm `~/.local/bin` is on the PATH only through
  `~/.profile`. The runner doesn't change the PATH.
- `stop` calls `bin/sandbox` from the share. That is an accepted VM→host
  path; the app logs a warning for any other share path in `start`, `stop`
  or `connect`.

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
   `-o ExitOnForwardFailure=yes -R 127.0.0.1:<port>:127.0.0.1:<port>
   '~/.cache/thoughttree/runner-<hash> runner'` appended (ssh accepts
   options after the destination), and waits up to 60 s for the runner's
   hello. The connect process gets its own process group and is signalled
   when the app dies. Its stderr goes to the app log.
3. **Drop.** If the connection ends, running agents on the runner fail, the
   runner goes back to *stopped*, and the next spawn runs `start` and
   `connect` again. The agents' error says `connection to the runner lost`,
   also when the runner was told to stop and interrupted claude itself
   (`the runner was stopped`).
4. **Stop.** At app exit the app closes the connection (the runner
   interrupts its claude processes) and runs `stop`, but only if a `start`
   in this app session printed `started`: a VM you started yourself keeps
   running. The *Stop runner* button does the same, but always runs `stop`,
   since you press it on purpose.

Errors the app shows:

| Situation | Error |
|---|---|
| `start` exits non-zero | `runner devvm: start: exit status N: <last stderr lines>` |
| `start` takes too long | `runner devvm: start: did not finish within 2m0s` (its process group is killed) |
| the app's port is taken in the VM | `runner devvm: connect: port P in use in the VM: free it, then spawn again` |
| ssh fails | `runner devvm: connect: exit status 255: <ssh's message>` |
| no hello | `runner devvm: connect: no answer from the runner within 1m0s` |

## The start script

`~/.config/thoughttree/runners/devvm-start`, executable, outside every share:

```sh
#!/bin/sh
# devvm-start <binary> <hash>: VM up, ssh ready, runner binary in place.
# stdout carries only "started"; everything else goes to stderr.
set -eu
bin=$1 hash=$2
vm=dev-vm host=dev@192.168.100.2
export SANDBOX_NAME=$vm SANDBOX_IP=192.168.100.2 SANDBOX_MAC=52:54:00:00:02:01
ssh="ssh -o BatchMode=yes -o ControlPath=none -o UserKnownHostsFile=$HOME/.local/share/melt-sandbox/$vm/known_hosts"

was=$(LC_ALL=C virsh -c qemu:///system domstate $vm 2>/dev/null || echo unknown)
~/dev/melt/dev-vm/bin/sandbox start >&2   # starts the VM if needed, waits for ssh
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
