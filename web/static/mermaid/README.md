# Mermaid

[Mermaid](https://mermaid.js.org) 12.4.1, which draws the diagrams in memos (see `web/diagram.ts`). These are unmodified files of the npm package `mermaid`, under the MIT licence (see `LICENSE` and `THIRD_PARTY_NOTICES`):

| File | In the package |
|---|---|
| `mermaid.min.js` | `dist/mermaid.min.js` |
| `LICENSE` | `LICENSE` |
| `THIRD_PARTY_NOTICES` | `THIRD_PARTY_NOTICES` |

Origin: <https://registry.npmjs.org/mermaid/-/mermaid-12.4.1.tgz>, SHA-512 (base64, as the registry gives it under `dist.integrity`):

```
8uCLCSeow+N6CrNzAB54lbNFipC1DOPXZeOTeSlfvJaNUohg0A9eebmJNxs4Ik/OyEDqmF2thvyCzkwkmNnTtg==
```

The server lets browsers keep these files for good (`immutable` in `web/web.go`); `web/diagram.ts` asks for `mermaid.min.js` with its version, so that they fetch it again after an upgrade.

## Upgrade

1. Look up the new version's `dist.tarball` and `dist.integrity` at `https://registry.npmjs.org/mermaid/<version>`.
2. Download the tarball and compare its hash: `openssl dgst -sha512 -binary mermaid-<version>.tgz | base64 -w0`.
3. Unpack it, copy the three files here and update this file.
4. Set `version` in `web/diagram.ts` to the new version, and check that `mermaid.initialize` and `mermaid.render` still work as it uses them (v13 changed the API).
5. Run `go generate ./web`, then look at a memo with a diagram in a browser.
