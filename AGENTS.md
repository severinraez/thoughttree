# Instructions for coding agents

## Teach Go as we go

The maintainer is learning Go. When they use a Go concept or term wrongly, or one from another language that doesn't carry over, correct them before doing the work, and keep it short:

1. Say what they said and why it's off in Go.
2. Give the correct Go term or idiom, with a small example if it helps.
3. Then carry on with the task using the correct term.

This covers terminology (module, package, command, subpackage, type, method, interface, ...) as well as ideas such as where code should live, error handling, naming, visibility (exported vs unexported) and project layout. Don't correct things that are only a matter of style preference.

## Headless browser

Inside nclaude, use `scripts/chrome` to look at pages: it runs headless Chrome with a throwaway profile. Arguments are passed through to Chrome, for example:

```sh
scripts/chrome --screenshot="$TMPDIR/shot.png" --window-size=1280,800 http://localhost:8080/
scripts/chrome --dump-dom http://localhost:8080/
```

Read the screenshot to check it. The sandbox only lets Chrome reach localhost and the domains allowed in `nono/claude.json`.
