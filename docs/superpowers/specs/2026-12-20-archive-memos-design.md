# Archive memos

## Intent

The user can archive a memo from the web UI. An archived memo leaves the canvas and is frozen: nobody changes it any more. From then on agents find it only when they ask for archived memos explicitly, with an `archived` parameter on the MCP tools. By default an idea looks to the agents as if the memo were gone.

## Goals

- An **Archive** action on each memo in the web UI.
- Archived memos are not shown on the canvas.
- The MCP tools that list or search memos leave archived memos out unless called with `archived: true`.
- Archived memos cannot be changed by anyone.
- A link to or from an archived memo is marked archived, on both memos that store it.
- The control agent learns which memos the user archived, with its next prompt, without a turn being started for it.

## Non-goals

- Unarchiving. Nothing in the UI or the tools brings a memo back. (Call made while writing this design, read from "only discoverable via MCP from there on"; easy to add later because the data is kept.)
- A UI view of archived memos.
- Deleting memos.

## Anti-goals

- An agent quietly changing an archived memo, or quietly bringing it back by linking to it.
- An agent's update to a live memo undoing the archived mark on one of its links (see Versions).
- Breaking memo files that already exist on disk.

## Approaches considered

1. **Second list, `ArchivedLinks []string`, next to `Links`.** Archiving moves IDs from one list to the other on both memos. No file format change; code that treats `Links` as IDs keeps working. Cost: two lists to keep in step.
2. **Links become records, `Links []Link` with `Link{ID string; Archived bool}`.** Room for more per-link properties later (label, direction). Changes the file format, so old files need reading support, and every user of `Links` changes.
3. (Not pursued) Store `Archived` only on the memo and work out a link's state when reading. The maintainer chose to store the state on the links themselves.

**Chosen: 2**, by the maintainer.

## Design

### Store (`store` package)

- `Memo` gets `ArchivedAt time.Time \`json:"archived_at,omitzero"\``: the zero time means not archived (decided with the maintainer, instead of a boolean). A method `func (m Memo) Archived() bool { return !m.ArchivedAt.IsZero() }` reads it. `omitzero` keeps the field out of the file while it is zero (`omitempty` would not, because a struct is never empty).
- `Idea` gets `ArchiveToldAt time.Time \`json:"archive_told_at,omitzero"\``: up to which archive time the control agent has been told (see App). A store method `SetArchiveToldAt(ideaID string, t time.Time) error` sets it; it does not touch any memo.
- New type `Link struct { ID string \`json:"id"\`; Archived bool \`json:"archived,omitempty"\` }`. `Memo.Links` becomes `[]Link`.
- Old files are converted by **migration 1** of the migration system (`docs/superpowers/specs/2026-12-20-migrations-design.md`, built first, on the `migrations` branch). No custom `UnmarshalJSON` is needed.
  - Up: in every memo file, each string in `links` becomes `{"id": s}`. Entries that are already objects are left as they are, so the step is idempotent.
  - Down: refuses if any memo is archived, naming how many. With `force`: it removes `archived_at` from the memos and `archive_told_at` from the ideas, turns every link back into its ID string (archived links included, so they become ordinary links again), and leaves the rest as it is.
- `Store.ArchiveMemo(ideaID, memoID string) error`, under the store lock:
  - fails with `ErrNotFound` if the memo does not exist; if it is already archived, does nothing and returns nil (archiving is idempotent);
  - sets `ArchivedAt` to now on the memo and `Archived` on every one of its links;
  - for every linked memo, sets `Archived` on that memo's link back to it;
  - raises the version and `Updated` of every memo it writes (the archived one and each neighbour), like `LinkMemos` does.
- Every changing store method refuses an archived memo with a new error `ErrArchived` (`errors.New("memo is archived")`): `UpdateMemo`, `LinkMemos` (if either side is archived), `AddInput` on a memo, `SetPosition`, `SetSize`. `Memo`, `Memos` and `SearchMemos` still return archived memos; filtering is the caller's job.
- `Layout`: the archived memo's frame may stay in the stored layout; the web layer ignores it. (Builder may drop it instead.)
- Unread: `ArchiveMemo` callers clear the archived memo's unread marker (`MarkSeen` or an equivalent removal).

### Versions

Archiving B raises A's version when A links to B. This is required: `app.UpdateMemo` reads a memo, changes title/content and passes the whole memo back, links included. Without the version bump, an update that read A before the archiving would write back A's old links and undo the mark. With it, the update gets `ErrConflict`, and the agent rereads and retries, as it already does.

### App (`app` package)

- `App.ArchiveMemo(ideaID, memoID string) error`, called by the web layer (the user, not an agent). It calls the store, clears the unread marker and publishes an idea event so open pages update.
- **Telling the control agent** (decided with the maintainer). Worked out when the prompt is built, the same way `suspendedNoteLocked` is, not through `rec.Note`. `Note` would not work: a note added mid-turn is cleared unread by `endTurnLocked`; `leftStopped` reads "idle with a Note" as "left stopped by the user"; and with no control agent there is nothing to attach a note to.
  - In `promptLocked`, for control agents only, after the suspended note: list the idea's memos with `ArchivedAt` after the idea's `ArchiveToldAt`, oldest first, e.g. "The user archived these memos since your last message: b1 "Balcony", c4 "Garage". They can no longer be changed; get_idea and search_memos list them only with archived: true."
  - Right after building the prompt, set the idea's `ArchiveToldAt` to the latest `ArchivedAt` it listed (not to the current time, so a memo archived in between is not skipped). A memo archived during the turn is thus listed with the next prompt.
  - Subagents are never told.
  - Because the marker is on the idea, not the agent record, a successor control agent is not told again what its predecessor heard. It is told about memos archived while no control agent was running.
  - No turn is started for this. Telling the agent at once would cost a turn and tokens per archive even when there is nothing to do.
- Tool methods:
  - `GetIdea(c, archived bool)`: leaves out archived memos unless `archived`.
  - `SearchMemos(c, query, archived bool)`: the same.
  - `GetIdea` and `SearchMemos` use `Memo.Archived()` for filtering.
  - `GetMemo`: returns an archived memo too, since it takes an ID and cannot be used to discover anything. The result says it is archived.
  - `UpdateMemo`, `LinkMemos`: get `store.ErrArchived` from the store; the error text tells the agent the memo is archived and cannot be changed.
  - `CreateMemo` with an archived memo in `link_to`: refused with the same error, before anything is created.
  - `SpawnAgent` with an archived `memo_id`: refused with the same error.
- Subagents already running on a memo that gets archived keep running. Their results go to the control agent as usual.

### MCP tools (`mcpserver` package)

- `get_idea` and `search_memos` get an optional input `archived bool` (`json:"archived,omitempty"`), described as "also include archived memos and archived links". Default false.
- `memoRef` and `memoOutput` get `archived_at` (a time, left out when the memo is not archived). Their `links` become a list of `{id, archived}` objects:
  - without `archived: true`, archived links are left out of `links` (so a live memo does not point the agent at an archived one);
  - with `archived: true`, all links are listed, each with its `archived` flag.
- `get_memo` takes `archived` as well, with the same effect on `links`. It always returns the memo itself, archived or not, with `archived_at` set on an archived one.
- Tool descriptions say that archived memos cannot be changed.

### Web (`web` package, templates, `live.ts`)

- New route `POST /ideas/{id}/memos/{memo}/archive` → `App.ArchiveMemo`. 204 on success, 404 for an unknown memo.
- The memo frame template gets an **Archive** control next to the existing memo controls (the maximise button). Because archiving cannot be undone, the click asks for confirmation (`confirm("Archive this memo? It can't be changed or restored.")`).
- The idea view (`web/view.go`) leaves out archived memos and archived links, so no card and no link line is drawn for them.
- The live update after the event removes the card. It uses the existing re-render path, so nothing special is needed if that path already handles a memo that disappears; otherwise `live.ts` removes the card.
- Rebuild `app.css` and the scripts with `go generate ./web` per AGENTS.md.

### Docs

Update `design.md`: the Memo concept (archived), the store API list (`ArchiveMemo`, `Link`, `ErrArchived`, `SetArchiveToldAt`), the tool list (the `archived` parameter), the memo versions section (archiving raises the neighbours' versions), and what the control agent is told with its prompts.

## Left to the builder

- The look and placement of the Archive control, within the existing memo frame template.
- Whether the archived memo's layout frame is dropped or kept.
- Exact wording of error messages and tool descriptions.
- Tests: migration 1 (up and down, idempotent, down refuses without force), store (archiving marks both sides and raises both versions; changes are refused), app (filtering, refusals; the archive list is added once, only for control agents, carries over to a successor, and a memo archived mid-turn comes with the next prompt), mcpserver (the `archived` parameter), web (route and view filtering).
