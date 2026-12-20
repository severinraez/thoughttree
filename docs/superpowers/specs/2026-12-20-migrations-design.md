# Schema migrations for the ideas folder

## Intent

The files in the ideas folder are about to change shape: archiving memos turns a memo's links from plain IDs into records. Changes like that should not strand data. A newer build brings an ideas folder up to its format on its own. The maintainer can take the folder back down to an older format before running an older build. A build never touches a folder whose format it doesn't know.

## Goals

- The ideas folder has a schema version.
- Migrations are an ordered list in the code. Each one has an up and a down step.
- On startup the app migrates the folder up to the latest version without being asked (option A, chosen by the maintainer).
- `-migrate-to N` migrates up or down to version N and exits, without starting the server.
- From this build on, a build that finds a schema version newer than it knows stops with a clear error (decided by the maintainer).
- A migration that stops halfway does not leave the folder unusable.

## Non-goals

- Protecting builds made before this one. They have no version check, so they will still fail, or misread files, on a migrated folder.
- Migrating individual files lazily as they are read.
- Version numbers per idea or per file.

## Anti-goals

- A build quietly reading or writing a folder whose version is newer than it knows.
- A down step losing data without the maintainer saying it's fine.
- A crash during a migration leaving files half in one format and half in the other, with no way back.

## Approaches considered

- **A. Up runs at startup, down is manual (`-migrate-to N`).** Chosen.
- B. Both directions are manual, and the app refuses to start while behind. Gives more control, but costs an extra command for every schema change, in every worktree's throwaway ideas folder.
- Lazy migration per file as it is read. Rejected: a down step would still have to visit every file, and it gives no single version to check.

## Design

### Version file

- `<ideas>/schema.json` holds `{"version": N}` and, while a step is running, the version it is going to: `{"version": N, "step_to": M}`, with M = N+1 for an up step or N-1 for a down step. It is written atomically with the existing `writeFile`. (Call made while writing this design, after review: a down step that stops halfway must not leave a folder that looks finished.)
- A build that finds a field in `schema.json` it doesn't know aborts, as it does for a version it doesn't know.
- A folder without `schema.json`:
  - if it holds no idea folders (it is new or empty), it is at the latest version. `Open` writes `schema.json` with the latest version and runs no migrations;
  - otherwise it is at version 0, which is today's format.

### Migrations (in `store`, unexported)

```go
type migration struct {
	name string                              // short, for logs: "links as records"
	up   func(dir string) error              // from version i to i+1
	down func(dir string, force bool) error  // from version i+1 to i
}

var migrations = []migration{ /* index i takes version i to i+1 */ }

const latest = len(migrations) // latest schema version this build knows
```

- Migrations work on raw JSON: `map[string]any` or `json.RawMessage`, never the current `Memo`/`Idea` types. Those types will keep changing, and a migration has to keep doing exactly what it did when it was written.
- Each step must be **idempotent per file**: running it again on a file it has already converted leaves that file as it is. This is how an interrupted migration is recovered (see Crash safety).
- A `down` step may refuse with an error if going down would lose data. Given `force`, it goes ahead and loses it. The error says what would be lost and that `-force` accepts it. **It decides before writing anything**: it scans every file first, then converts. A refusal therefore never leaves the folder half converted. (Call made while writing this design.)
- This change ships with **no migrations** (`latest` = 0). The first one comes with archiving memos.

### Running migrations

Exported: `func Migrate(dir string, to int, force bool, logf func(format string, args ...any)) error`.

1. Read the current version (as above).
2. If the current version is above `latest`: return `ErrSchemaTooNew`, wrapped in an error that names both versions and says to run the newer build with `-migrate-to <latest>`.
3. If `to` is above `latest` or below 0: return an error.
4. If the current version equals `to`: do nothing.
5. Otherwise copy the whole folder to `<ideas>/.migrations/backup-v<from>-to-v<to>-<UTC time, 20261220T153000Z>/`, leaving out `.migrations` itself.
6. Run the steps one by one: the ups from `from` to `to`, or the downs from `from` back to `to`. Before each step, write `step_to` to `schema.json`. After it, write the new version and remove `step_to`. If a step fails, stop: `schema.json` still names the last version that finished, and `step_to` the step that didn't.
   - If `schema.json` already has a `step_to` when `Migrate` starts, it first runs that step again until it finishes (steps are idempotent per file), and only then goes on towards `to`.
7. Log each step through `logf`: its name, its direction and the version reached. Log the backup path too.

`Open(dir)` calls `Migrate(dir, latest, false, log.Printf)` after creating the folder. If it fails, `Open` returns the error, so the app does not start.

An interrupted **down** step (`step_to` < `version`) is not finished at startup, because startup only migrates up. `Open` refuses with an error that says to run `-migrate-to <step_to>` (or lower) again. An interrupted up step is finished at startup like any pending up.

### Crash safety

- Single files are already written atomically.
- A step that stops halfway leaves some files converted and some not. `schema.json` still holds the old version, and `step_to` marks the step as unfinished. Running again repeats the step, which is safe because steps are idempotent per file. An interrupted up step is repeated at the next startup. An interrupted down step makes startup refuse until `-migrate-to` is run again.
- The backup is the way out if a step has a bug. Restoring it is manual: copy the backup's contents back over the folder. Nothing deletes backups automatically.
- `.migrations` starts with a dot, so it doesn't pass `validID`, and `Ideas()` already skips it.

### Command line (`main.go`)

- New flags:
  - `-migrate-to N`: migrate the ideas folder to version N, then exit. Default -1, meaning not set.
  - `-force`: let a down step lose data. Only used together with `-migrate-to`.
- With `-migrate-to`, `main` still takes the address first (`net.Listen` on `-addr`), as it does today before touching the ideas. That keeps it from migrating under an app running on the same address. It then calls `store.Migrate` and exits without starting the server. Limitation: an app running on a *different* address is not detected. That is the same guard the app relies on today.
- Without `-migrate-to`, startup is unchanged apart from `Open` migrating up.
- `-force` without `-migrate-to` is an error.

### Tests

- Version detection: a fresh empty folder ends at `latest`; a folder with ideas but no `schema.json` is at version 0; a version above `latest` gives `ErrSchemaTooNew` and leaves every file untouched.
- Interrupted steps: with `step_to` set, an up is finished by `Open`; a down makes `Open` refuse, and `Migrate` to that version finishes it. An unknown field in `schema.json` aborts.
- With fake migrations injected (the `migrations` slice is swapped in the test): up and down run in order and in the right direction; `schema.json` follows each step; a failing step stops with the version left at the last success; a second run after a failure finishes; a backup exists and leaves out `.migrations`; a refusing down step fails without `force` and goes ahead with it.
- `Ideas()` ignores `.migrations`.

### Docs

Add a "Schema migrations" section to `design.md`, next to the store's on-disk layout. It covers the version file, the rules for writing a migration (raw JSON, idempotent, up and down, refuse instead of losing data) and how to go back to an older build: run the current build with `-migrate-to <old version>`, then start the old build.

## Left to the builder

- How migrations are made swappable in tests: a package-level variable, or a `migrate` function that takes the list as a parameter.
- The exact wording of log lines and errors.
- How the folder is copied (a plain recursive walk is fine; images are copied as they are).
