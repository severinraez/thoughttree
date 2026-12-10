# Instructions for coding agents

## Teach Go as we go

The maintainer is learning Go. When they use a Go concept or term wrongly, or one from another language that doesn't carry over, correct them before doing the work, and keep it short:

1. Say what they said and why it's off in Go.
2. Give the correct Go term or idiom, with a small example if it helps.
3. Then carry on with the task using the correct term.

This covers terminology (module, package, command, subpackage, type, method, interface, ...) as well as ideas such as where code should live, error handling, naming, visibility (exported vs unexported) and project layout. Don't correct things that are only a matter of style preference.

## Sandbox

You usually run in a nono sandbox, started either by `nclaude` or by `nthoughttree` (as a subagent of thoughttree). Both have the same policy, `nono/sandbox.sh`, so what is said about nclaude below holds for both.

## Feature requests

Implement each new feature request in its own git worktree under `.claude/worktrees/`, not in the main checkout.

When it's done, start the app from that worktree, leave it running and give the maintainer the URL so they can try the feature. Pick a free port in 8080-8089 and a throwaway ideas directory, so it doesn't clash with an app that is already running:

```sh
setsid nohup go run . -ideas "$TMPDIR/ideas" -addr localhost:8081 -launcher '' >"$TMPDIR/app.log" 2>&1 &
```

`setsid nohup` keeps the app running after your turn ends. Never stop an app you did not start: it may be the one you are running in.

`-launcher ''` is needed inside nclaude, where the subagent sandbox can't be nested.

## Headless browser

Inside nclaude, use `scripts/chrome` to look at pages: it runs headless Chrome with a throwaway profile. Arguments are passed through to Chrome, for example:

```sh
scripts/chrome --screenshot="$TMPDIR/shot.png" --window-size=1280,800 http://localhost:8080/
scripts/chrome --dump-dom http://localhost:8080/
```

Read the screenshot to check it. The sandbox only lets Chrome reach localhost and the domains allowed in `nono/claude.json`.

## Stylesheet

After changing `web/input.css` or the classes in `web/templates`, run `go generate ./web` and keep the rebuilt `web/static/app.css`; never edit that file by hand. It uses `scripts/tailwindcss`, which downloads a pinned Tailwind CLI to `.tools/` on its first run. Inside nclaude that download is blocked: ask the maintainer to run `scripts/tailwindcss --help` once outside the sandbox (once per worktree).

## Script

The browser scripts are TypeScript: `web/live.ts`, `web/composer.ts` and `web/markdown.ts`. After changing them, run `go generate ./web` and keep the rebuilt `.js` files of the same names in `web/static`; never edit those by hand. A new file must be listed in `web/tsconfig.json`. Type errors make the command fail. It uses `scripts/tsc`, which downloads a pinned TypeScript compiler to `.tools/` on its first run. If the sandbox blocks that download, ask the maintainer to run `scripts/tsc --version` once outside it.

`web/static/quill` holds the Quill editor, unmodified. Its `README.md` says where it is from and how to upgrade it.

## Commits

Commits are normally signed, but the signing key is out of reach inside nclaude. Committing unsigned is fine there: use `git commit --no-gpg-sign`. Pushing over SSH is blocked too, so ask the maintainer to push.
