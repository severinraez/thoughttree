# Link-drag mockups

Static mockups of linking memos by drag and drop. Nothing is wired up.

- `seed/` fills an ideas directory with the sample idea; `base.html` is the
  idea page as the app rendered it (`scripts/chrome --dump-dom`).
- `mock.html` is that page without its scripts, plus `mock.css` and
  `mock.js`, which stage one scene per URL hash.
- Screenshots: for s in a-hover a-drag b-hover b-drag c-drag refuse done u-chip u-line u-drag; do
  scripts/chrome --screenshot="$PWD/mockups/link-drag/shots/$s.png"
  --window-size=1400,820 "file://$PWD/mockups/link-drag/mock.html#$s"; done
