# Quill

[Quill](https://quilljs.com) 2.0.3, the editor in the composers. These are unmodified files of the npm package `quill`, under the BSD 3-Clause licence (see `LICENSE`):

| File | In the package |
|---|---|
| `quill.js` | `dist/quill.js` |
| `quill.bubble.css` | `dist/quill.bubble.css` |
| `LICENSE` | `LICENSE` |

Origin: <https://registry.npmjs.org/quill/-/quill-2.0.3.tgz>, SHA-512 (base64, as the registry gives it under `dist.integrity`):

```
xEYQBqfYx/sfb33VJiKnSJp8ehloavImQ2A6564GAbqG55PGw1dAWUn1MUbQB62t0azawUS2CZZhWCjO8gRvTw==
```

## Upgrade

1. Look up the new version's `dist.tarball` and `dist.integrity` at `https://registry.npmjs.org/quill/<version>`.
2. Download the tarball and compare its hash: `openssl dgst -sha512 -binary quill-<version>.tgz | base64 -w0`.
3. Unpack it, copy the three files here and update this file.
4. Check `web/quill.d.ts` against the package's types, and what `web/composer.ts` changes in Quill: key bindings (by name), the uploader, the link and image formats, the code block icon. `web/input.css` restyles the bubble theme.
5. Run `go generate ./web`, then try the composers in a browser.
