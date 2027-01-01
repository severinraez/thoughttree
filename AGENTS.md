# Instructions for coding agents

## Teach Go as we go

The maintainer is learning Go. When they use a Go concept or term wrongly, or one from another language that doesn't carry over, correct them before doing the work, and keep it short:

1. Say what they said and why it's off in Go.
2. Give the correct Go term or idiom, with a small example if it helps.
3. Then carry on with the task using the correct term.

This covers terminology (module, package, command, subpackage, type, method, interface, ...) as well as ideas such as where code should live, error handling, naming, visibility (exported vs unexported) and project layout. Don't correct things that are only a matter of style preference.

## Sandbox

You usually run in a nono sandbox, started either by `nclaude` or by `nthoughttree` (as a subagent of thoughttree). Both have the same policy, `nono/sandbox.sh`, so what is said about nclaude below holds for both.

Tools installed with mise (`node`, `npm`, `npx`, `prettier`, `ruby`, `kubectl`) don't run in the sandbox. They fail with "Permission denied" or `mise ERROR error parsing config file`. Don't look for another way to start them. Write helper scripts in Python (`python3`, standard library only) or Go. The build doesn't need Node: `scripts/tsc` and `scripts/tailwindcss` are native programs.

Put temporary files in `$TMPDIR`, not directly in `/tmp`, which is write-only.

## Feature requests

Implement each new feature request in its own git worktree under `.claude/worktrees/`, not in the main checkout.

When it's done, start the app from that worktree with `scripts/testapp`, leave it running and give the maintainer the URL so they can try the feature:

```sh
scripts/testapp start        # first free port in 8080-8129
scripts/testapp start 8083   # or a given one; extra arguments go to the app
```

Start apps only this way, also for your own tests. `start` returns once your app answers and prints its URL, and nothing else, to stdout. If it fails, there is no app of yours: another app, even the maintainer's, may be on the port you had in mind. So stop there, and send test data only to the URL it printed, never to a port you assume is yours:

```sh
url=$(scripts/testapp start) || exit 1
curl -s "$url"
```

When you give the URL in a memo, make it a link, so the maintainer can click it: `[test app](http://localhost:8083/)` or `<http://localhost:8083/>`. A bare `http://localhost:8083/` stays plain text (so does `127.0.0.1`): only addresses with a domain name, like `example.com`, become links by themselves.

It runs the app in its own session (`setsid nohup`), so it keeps running after your turn ends, with a new, empty ideas directory for every start and `-launcher ''` (the subagent sandbox can't be nested inside nclaude). To start on existing data, pass `-ideas DIR`. It prints the log file, the ideas directory and the PID to stderr, and records the app so it can be found again.

It also passes `-label` with the worktree's name, which marks every page as a test instance: the tab title starts with `[name]` and the name is on an amber pill at the top of the left bar (on the new-idea page, in the header, which is amber). That way the maintainer can tell it from the real app, and from other test apps. Pass your own `-label` among the extra arguments to override the name.

`scripts/testapp list` shows the test apps that are running, and ports taken by apps it didn't start. `scripts/testapp stop PORT NAME` stops one; `NAME` is its worktree's name, as in `list`. It refuses if the app on that port is from another worktree. Never stop an app you did not start: it may be the one you are running in. The one exception is a test app whose feature is already merged. If no port is free, you may stop such an app and start yours in its place. `scripts/testapp list` shows the worktree each app runs in. The feature counts as merged if that worktree's branch is listed by `git branch --merged <working branch>`. Stop it only with `scripts/testapp stop`, never an app that `list` marks as not started by testapp.

Apps started under an earlier sandbox can't be stopped from yours, even if you started them: Landlock only lets a sandbox signal its own processes, and every restart of nthoughttree or nclaude makes a new sandbox. `stop` then fails with "Operation not permitted". Don't try other ways around it; tell the maintainer that nthoughttree offers to stop old test apps when it starts, or that `scripts/testapp prune` does it outside the sandbox. Start your app on another port meanwhile.

A running sandbox keeps the ports it was started with. If `start` says that a port is not open in this sandbox, use another one.

## Headless browser

Inside nclaude, use `scripts/chrome` to look at pages: it runs headless Chrome with a throwaway profile. Arguments are passed through to Chrome, for example:

```sh
scripts/chrome --screenshot="$TMPDIR/shot.png" --window-size=1280,800 http://localhost:8080/
scripts/chrome --dump-dom http://localhost:8080/
```

Read the screenshot to check it. The sandbox only lets Chrome reach localhost and the domains allowed in `nono/claude.json`.

`--dump-dom` and `--screenshot` may finish before the page's scripts have (for example before Mermaid diagrams are drawn), and `--virtual-time-budget` hangs on the app's pages. To wait, click or read the console, control Chrome from a Python script with `--remote-debugging-pipe`: Chrome reads commands on file descriptor 3 and writes replies on 4, as JSON messages that each end in a NUL byte. `--remote-debugging-port` doesn't work: the sandbox only opens ports 8080-8129, which the apps need.

## Stylesheet

After changing `web/input.css` or the classes in `web/templates`, run `go generate ./web` and keep the rebuilt `web/static/app.css`; never edit that file by hand. It uses `scripts/tailwindcss`, which downloads a pinned Tailwind CLI to `.tools/` on its first run. Worktrees share the main checkout's `.tools/`. Inside nclaude the download is blocked: if the CLI is missing, ask the maintainer to run `scripts/tailwindcss --help` once outside the sandbox. Don't work around a blocked download or a sandbox denial (copying files, changing `GOPATH` and the like): stop and ask.

## Script

The browser scripts are TypeScript: `web/live.ts`, `web/composer.ts` and `web/markdown.ts`. After changing them, run `go generate ./web` and keep the rebuilt `.js` files of the same names in `web/static`; never edit those by hand. A new file must be listed in `web/tsconfig.json`. Type errors make the command fail. It uses `scripts/tsc`, which downloads a pinned TypeScript compiler to `.tools/` on its first run. If the sandbox blocks that download, ask the maintainer to run `scripts/tsc --version` once outside it.

`web/static/quill` holds the Quill editor, unmodified. Its `README.md` says where it is from and how to upgrade it.

## Commits

Commits are normally signed, but the signing key is out of reach inside nclaude. Committing unsigned is fine there: use `git commit --no-gpg-sign`. Pushing over SSH is blocked too, so ask the maintainer to push.
