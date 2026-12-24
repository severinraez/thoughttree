# thoughttree

thoughttree is for working on ideas together with agents. An idea grows as a graph of linked memos, which you edit in a web UI. See [design.md](design.md) for how it works.

## Use it

1. Install [Go](https://go.dev/dl/) 1.21 or newer. It downloads the version that `go.mod` asks for by itself.
2. Install [Claude Code](https://claude.com/claude-code), then run `claude` once to log in.
3. Install the app from the repository root. This puts `thoughttree` into `~/go/bin`, which should be in your `PATH`:

   ```sh
   go install .
   ```

4. Start it in the folder the agents should work in, and open <http://localhost:8080>:

   ```sh
   thoughttree -ideas ~/ideas
   ```

   `-ideas` is the directory the ideas are stored in. Keep it outside the directory subagents work in (`-workdir`, by default the current one).

The first start asks how agents may run. With `y` they run Claude Code on your machine in auto mode, **without a sandbox and with your rights**; the question lists what that gives them access to. With `N` you configure it yourself, for example with fewer permissions, in a sandbox or in a VM: see [docs/runners.md](docs/runners.md). The answer is in `~/.config/thoughttree/runners.json`; delete that file to be asked again.

## Develop it

The sandbox scripts (`nclaude`, `nthoughttree`, `scripts/nagent`) need Linux, as they rely on Landlock, and [nono](https://github.com/always-further/nono), the sandbox that agents run in.

### Run agents in the sandbox

From the repository root, this runs each subagent in a sandbox that can write only the directory it works in, its temp dir and Claude Code's own files:

```sh
go run . -ideas ~/ideas -launcher scripts/nagent
```

With `-launcher` the app doesn't ask at the first start. To make the sandbox permanent, configure it as in the [example](docs/runners.md#example). Agents in the sandbox can only reach the app on ports 8080-8129, so stay in that range when you change `-addr`.

### Extra read-only directories

To let agents read other directories, say a library you work on next to this one, list them in `~/.config/thoughttree/read-dirs` (`$XDG_CONFIG_HOME` if set), one per line. `nono/read-dirs.example` shows the format. `nclaude`, `nthoughttree` and `scripts/nagent` grant them read-only in their sandbox; restart to apply a change. `NONO_READ_DIRS=dir1:dir2` overrides the file for one run.

The file lies outside every sandbox on purpose, so agents can't add to it. A grant covers the whole tree, `.git` and any secrets in it included, and agents can send what they read to the web.

When you start the app yourself, pass the directories as `-read-dir` (repeatable): the app tells the subagents about them, and passes them to `scripts/nagent` in place of the file. `nthoughttree` does that for you.

### Develop with nclaude

`./nclaude` runs Claude Code in a sandbox scoped to this repository. Besides Go, Claude Code and nono, set these up once, outside the sandbox:

1. Install the Go language server. Make sure `~/go/bin` is in your `PATH`. The check also creates gopls's cache directory, which the sandbox gives access to:

   ```sh
   go install golang.org/x/tools/gopls@latest
   gopls check main.go
   ```

2. Enable it in Claude Code:

   ```sh
   claude plugin install gopls-lsp@claude-plugins-official
   ```

3. Download the pinned build tools to `.tools/`. The sandbox blocks these downloads. `.tools/` is not in git; worktrees use the main checkout's, so this is needed once, and again only when a pinned version changes:

   ```sh
   scripts/tailwindcss --help
   scripts/tsc --version
   ```

   `scripts/tsc` is also the TypeScript language server. `nclaude` sets that up itself, through the plugin in `nono/typescript-lsp`.

4. Optional: install Google Chrome to `/opt/google/chrome` (where its Linux packages put it), so that agents can look at pages with `scripts/chrome`.

Then start `./nclaude`. Arguments are passed on to `claude`.

The sandbox can read and write `~/ideas` (`nclaude` creates it if missing), so the app can run inside it. `scripts/nagent` cannot run in a nested sandbox, so turn it off there:

```sh
go run . -ideas ~/ideas -launcher ''
```

### Develop with thoughttree itself

`./nthoughttree` runs the app in the same sandbox as `nclaude` (both use `nono/sandbox.sh`), with subagents working on this repository. Do the setup steps for `nclaude` first; the language server is not needed. Then start it outside any sandbox:

```sh
./nthoughttree
```

It keeps its ideas in `~/ideas` and listens on <http://localhost:8080>. Arguments are passed on to thoughttree, for example `-addr localhost:8089`. The sandbox opens only ports 8080-8129, and only `~/ideas`, the repository and the temp dir are suitable for `-ideas`.

Things to know:

- All agents share this one sandbox, so unlike with `scripts/nagent`, subagents can write to `~/ideas` and reach only the domains in `nono/claude.json`. Web research on other sites is blocked.
- Subagents run only on this machine, even with other [runners](docs/runners.md) configured: the sandbox can neither read `~/.config/thoughttree/runners.json` nor use ssh. To use them, start the app outside the sandbox (`go run . -ideas ~/ideas`).
- The app runs the code it was started with. Restart it to use what the agents have changed. Agents that are still working are suspended; after the restart, a banner in each idea asks whether they continue. Stop it with Ctrl-C: `kill` ends `go run` but may not reach the app.
- Agents leave test apps running on ports 8080-8129 for you to try their work (`scripts/testapp`). After a restart they can't stop the ones they started before, because each run is a new sandbox, so `nthoughttree` lists those apps when it starts and asks whether to stop them. `scripts/testapp prune` does the same at any time.
