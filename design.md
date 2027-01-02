# thoughttree design

thoughttree is for working on ideas together with agents. An idea grows as a graph of linked memos. The user works on it in a web UI and talks to it memo by memo. A control agent takes the user's input and delegates work to subagents.

## Concepts

- **Idea:** what is being worked on, for example "building a house". It consists of memos.
- **Memo:** one linked part of an idea. It has content (text, lists, images) and links to other memos. The user, or the control agent at the user's request, can archive a memo: it leaves the canvas, nobody can change it any more, and agents see it only when they ask for archived memos. Only the user can undo it: a memo linked to an archived memo shows the link as a marked chip, and clicking it unarchives the memo and places it back on the canvas; the archive sidebar lists all archived memos with an Unarchive button each.
- **App:** the system of record. It stores ideas and memos, owns all agent sessions, serves the MCP server that agents use, and shows everything (memos, agents, their state) in the web UI. Only the app changes the idea, when agents ask it to through tool calls.
- **Input:** a user message on a memo or on the idea as a whole, written as rich text and kept as Markdown. Input is per memo for now; finer targets (an item in a list, a text selection) may come later.
- **Image:** a picture that the user adds to an input, or a subagent adds for a memo (`add_image`). It belongs to the idea, and any Markdown in the idea (inputs, memos, prompts to agents) can refer to it.
- **File:** a log, test output or any other file that the user sends with an input, or a subagent attaches to the idea (`add_file`) and links in a memo. Subagents download it (`get_file`); the user opens it with a click on the link, and can delete it.
- **Control agent:** one long-lived agent per idea (the app has many ideas, so many control agents). It gets input and subagent results from the app, decides what to do, changes memos and delegates work, all through the app's tools.
- **Subagent:** an agent that does one delegated piece of work in its own session. There are no fixed agent types: the control agent decides each subagent's task, prompt and tools when it spawns it. The control agent or the user can cancel a subagent.
- **CLI session:** a Claude session that the user starts themselves, in a terminal or an IDE, and that may read and change an idea's memos. The app does not run it: it only sees that it is connected and which memos it touches (see CLI sessions).
- **Agent record:** the app's entry for an agent: ID, role (control or subagent), session ID, task, status (running, idle, finished, cancelled, failed, suspended), the memo it concerns, its token usage, and the messages it still has to work on. For a subagent also the built-in tools it was given.

## Use cases

### Start an idea

1. The user starts an idea: "What does a house need?"
2. The app sends the input to the control agent.
3. The control agent calls `spawn_agent` with a task. The app checks the limits, creates a session, records the agent and shows it in the UI.
4. The subagent works and finishes with its result: door, window, balcony.
5. The app sends the result to the control agent as a message.
6. The control agent calls `create_memo` with the list. The app creates the memo and shows it.

### Input on a memo

1. Next to "balcony" in the list memo, the user writes "research alternatives".
2. The app sends the input and the memo it concerns to the control agent.
3. The control agent delegates. It either spawns a new subagent or, if an existing subagent already has the context, calls `send_to_agent` to continue that subagent's session.
4. The subagent creates a memo "balcony alternatives", linked to the list memo. When its turn ends, the app tells the control agent which memos it changed.

### The idea grows

Agents add memos, link them and add pictures. Agents query the app for context instead of relying on chat history: the idea is the shared memory, and sessions are working memory. The user refers to memos and comments where the comments apply.

### Control agent rotation

The control agent's context grows with every message. When it reaches 250k tokens, the app asks it to hand over: it writes its handover into the idea's control handover memo (see [Agent memos and handovers](#agent-memos-and-handovers)) and calls `finish_work`. The app then starts a new control agent with a fresh context, which begins with that memo. The same happens when the user asks for it, and when the control agent has been idle long enough that its prompt cache is about to go cold (warm handover). Subagent sessions belong to the app, so they survive the rotation. The new control agent learns about the existing agents and the idea through `list_agents` and the query tools.

It also happens after an update of the app that changes its instructions or tools (see [Instructions after an update](#instructions-after-an-update)).

The app knows the context size from the last exchange's usage: `input_tokens + cache_creation_input_tokens + cache_read_input_tokens`.

### Instructions after an update

`claude` records a session's system prompt and tools at its start and reuses them on `--resume`, whatever it is passed then, until the conversation is compacted. An update of the app would therefore not reach the agents that have a session. So the app keeps, for each agent, which instructions it knows: `AgentRecord.Instructions` is a fingerprint of the app's system prompt and the MCP tools (`store.Instructions`), whose text is stored once per idea under that ID. `mcpserver.Handler` gives the app the tools (`App.SetToolDocs`). When an agent with a session gets its next message and the fingerprint differs:

- **Control agent:** it hands over first, and its successor gets the message (`handOverIfStaleLocked`). A message it was cut off at comes before the handover, as a successor would not know what is done already.
- **Subagent:** a note before the message says what differs: new and changed lines of the instructions in full, the start of those that no longer count, and the changed tools and fields (`updateNote`). It is repeated until a turn with it succeeds.

The user's instructions for subagents (`Idea.SubagentInstructions`) are part of this, in a field of their own (`store.Instructions.User`). `useInstructionsLocked` puts those for the agent's runner at the end of its system prompt before each turn, those for all runners first. If they changed, the note gives them in full.

An agent from before this was recorded counts as out of date; a subagent then gets everything in full. The runner choices of `spawn_agent` are left out, as the control agent is told in a note when the user changes them. A tool call that does not fit the fields is answered with the current ones (`showSchema`).

`--system-prompt-snapshot off` would make `claude` use the prompt and tools it is passed. It is not used: then any change to them, also by an update of `claude`, has the whole conversation read again without the prompt cache.

## App

- **Prompts:** the app writes every prompt an agent receives. A new control agent's first prompt is the user's input plus the control agent's instructions. After a rotation it is a continue prompt: the instructions plus where to find the state (the idea and `list_agents`). A subagent's first prompt is the task from `spawn_agent` plus subagent instructions.
- **Passing inputs on:** the control agent passes user inputs on by their IDs instead of copying them, which saves its output tokens and keeps them verbatim. Each input message's header names the input's ID, and `get_memo` and `get_idea` return input IDs, so that earlier inputs (decisions, answers to questions) can be passed on too. `spawn_agent` and `send_to_agent` take `inputs` (IDs) and a `note`, at least one of the two. The app writes the prompt: each input under the same header as in the control agent's message, verbatim, then the note under `[note from the control agent]`. Without inputs the note is the whole prompt. Unknown IDs refuse the call. Inputs on archived memos can be passed on.
- **Agent sessions:** the app creates and holds every session, using the `agents` package. The control agent never starts processes itself.
- **One turn at a time:** a session handles one `Send` at a time. The app queues messages to each agent (user input, subagent results, "finish work") and delivers them in order.
- **Limits:** the maximum number of concurrently running subagents, and the context size that triggers rotation (250k). `spawn_agent` refuses when the limit is reached and says why, so the control agent can wait or reuse an existing agent.
- **Storage:** the ideas directory is given when the app starts, with `-ideas <dir>` (required; created if missing). It holds one folder per idea. It should lie outside the directory that subagents work in, so they cannot change ideas except through the app.
- **Overview:** the app knows each agent's state from the calls it makes and the tool calls it serves, so it can show agents, their tasks, their memos and their usage without polling.

## MCP server

The app serves an MCP server over HTTP. Every `claude` instance connects to the same server, configured per agent:

```json
{"mcpServers": {"thoughttree": {"type": "http", "url": "http://localhost:8080/mcp",
  "headers": {"Authorization": "Bearer <per-agent token>"}}}}
```

The token identifies the calling agent, so the app knows who made each call and which tools that agent may use. Tools appear to Claude as `mcp__thoughttree__<tool>`. Each tool's input is JSON whose schema the app defines. In Go: `github.com/modelcontextprotocol/go-sdk`.

### Tools by role

- **Control agent:**
  - Query: `get_idea`, `get_memo`, `search_memos`, `get_image`
  - Memos: `create_memo`, `update_memo`, `link_memos`, `archive_memos`
  - Agents: `spawn_agent`, `send_to_agent`, `list_agents`, `cancel_agent`
  - Lifecycle: `finish_work`
- **Subagents:**
  - Query: `get_idea`, `get_memo`, `search_memos`, `get_image`
  - Memos: `create_memo`, `update_memo`, `edit_memo`, with two required fields more than the control agent's: `status` (answer, built, waiting for user; a memo that lays out options to choose from is waiting for user too; the page calls answer "agent replied" and waiting for user "waiting for you", see `memoStatus` in `web/view.go`) and `summary` (two or three sentences), and the optional `questions`. Linking happens through `link_to`; archiving stays with the control agent.
  - Images and files: `add_image`, `add_file`, `get_file` (see Files)
  - Helpers: `list_helper_changes` (see Helpers and skills)
- **CLI sessions** (the user's own): `get_idea`, `get_memo`, `search_memos`, `get_image`, `create_memo`, `update_memo`, `edit_memo`, `add_image`, `add_file`, `get_file` (see CLI sessions)

### Helpers and skills

A subagent can start helpers with claude's `Agent` tool, and use the skills installed where it runs (`Skill`). Helpers run inside the agent's session, so they are not agents of the app: they have no mailbox, no message can be written to them, and the control agent sees only their agent. The user's settings are per runner (`max_helpers`, `max_helper_depth`, `skills`; see `docs/runners.md`). With either limit at 0, the agent does not get the `Agent` tool. A skill with `context: fork` also starts a helper, even then.

- **Following them** (`agents/helper.go`): claude reports a helper's start and end (`task_started`, `task_notification` with `task_type: local_agent`), and with `--forward-subagent-text` also its messages, marked with `agent_id`. A claude that is too old for the option refuses to start. The turn then fails with an error that says so, and the control agent is asked to tell the user. Messages come in whole blocks, so there are no partial entries. claude does not say how many output tokens a helper's calls took, except for the last: the others are estimated from the length of what it wrote. Helpers of helpers are listed with the others.
- **Records** (`app/helpers.go`, `store/helper.go`): each helper has a record and a transcript of its own. They go with their agent on a reset and when it is pruned. Helpers that ran when the turn was cancelled or the app stopped are marked `stopped`.
- **Who changed a memo:** helpers use the agent's MCP connection and token. claude puts the ID of its tool call into the request's `_meta` (`claudecode/toolUseId`), and the app looks up in the stream who made that call. It waits up to 2 seconds for it; if it is not found, the change counts as the agent's. The change is stored in the helper's record, for `list_helper_changes`, and with the helper in the activity log. The control agent is told of it as the agent's. Who read a memo is found in the same way.
- **What helpers know:** not the agent's system prompt. The agent decides whether a helper writes memos, and tells it (`helperPrompt`). `skillPrompt` puts the app's instructions before those of skills. The instructions of the MCP server reach helpers too, so they don't tell them to write their results into memos.
- **Messages during a turn:** the helpers the agent waits for are moved to the background, as commands are, so it reads the message at once.
- **Stop** (`App.StopHelper`): a `stop_task` control request. claude tells the agent only "[Request interrupted by user for tool use]", on which it may stop working altogether, so the app adds a note.
- **Web** (`web/helper.go`, `templates/helpers.html`): the number at an agent's circle is how many of its helpers are running. The tooltip has a bar at the bottom with the agent and its helpers, the running ones first, and a card for each helper in place of the `Agent` call that started it (or above the `Skill` call). `live.ts` places the cards, which come with the `helpers` event. A click on either, or on "Helper of …" in a helper's head, loads that transcript into the same tooltip.

### Locking down the control agent

The control agent gets an allow-list:

- `--tools ""`: no built-in tools. In particular no `Agent` (so it can only delegate through `spawn_agent`) and no `Bash` (so it can't start `claude` itself). The built-ins are an allow-list rather than a deny-list (`--disallowedTools`), so tools added in later Claude Code versions stay off.
- `--strict-mcp-config --mcp-config <app server>`: only the app's MCP server, none of the user's.
- `--allowedTools "mcp__thoughttree__*"`: the app's tools are pre-approved, because in `-p` mode nobody can answer a permission prompt.
- `--append-system-prompt`: explains the role, and that delegating works only through `spawn_agent`.

Subagents get the built-ins the control agent chooses at spawn (for example `WebSearch`, `WebFetch`). The app may restrict those choices. On top, each gets `Agent` and `Skill`, unless its runner turns them off (see Helpers and skills); the control agent cannot choose these.

### File access

For the first prototype, agents can access only the directory the app was started in:

- The control agent has no built-in tools, so no file access at all. It sees the app only through MCP.
- Subagents run with that directory as their working directory, inside the `nono` sandbox (like `nclaude`). The sandbox allows only that directory, the temp dir and what Claude Code needs to store transcripts. Claude Code's own scoping of file tools to the working directory is a permission default, not enforcement; the sandbox enforces it.
- Extra read-only directories (`-read-dir`, from `~/.config/thoughttree/read-dirs` via `nthoughttree`): the sandbox grants them with nono's `--read`. Subagents get them as `--add-dir` and a line in their system prompt that names them; `scripts/nagent` gets them in `NONO_READ_DIRS`. The list lives outside every sandbox grant so agents cannot widen it. See `nono/read-dirs.sh`.

Settings sources (user, project and local `settings.json`) are separate from file access: they configure permissions, hooks and MCP servers. For the prototype, sessions load user and project settings (the default). `--bare` would skip hooks and scope the file tools, but it does not use the OAuth login, so it needs an API key.

### Subagent results

A subagent writes its result into memos itself. The app notes each `create_memo`, `update_memo` and `edit_memo` it makes during a turn, with status, summary and whether the memo has questions for the user, in its agent record (`changes`), so that they outlive a restart. Several changes to one memo count as one, with the last summary. For the user, each change also names the inputs it is for and what changed, see Replies to inputs under [Memo activity](#memo-activity).

### No agent without tools

`claude` works on without an MCP server that it can't reach. A subagent then can't read or write memos and returns its memo as text, which costs its tokens twice. So:

- **Before a turn on an `ssh` runner**, the mailbox has the runner open an MCP session with the agent's own URL and token (`RunnerExecutor.CheckMCP`, message `check` of the runner's protocol). If it can't, claude is not started.
- **When claude starts, on any runner and also for the control agent**, `agents` reads the state of the servers in `Config.RequireMCP` from the first init message. Unless it is `connected` or `pending`, claude is interrupted. A new session is dropped, as it can't be resumed; an existing one is kept and gets its tools back once the server answers. Later init messages of the same call are ignored, so that a connection lost during the work doesn't throw it away.
- **Both** fail the turn with an error that wraps `agents.ErrNoTools`. The control agent is told that its message was not worked on, and its prompt has it tell the user instead of trying again or moving the work to another runner.
- **If a result still comes back as text**, the control agent calls `create_memo` with `from_result`, the subagent's ID, instead of `content`: the app copies the agent's latest result (`App.CreateMemoFromResult`).

### Status, questions and partial edits

A memo's status and its questions for the user are fields of the memo (`status`, `questions`), not lines in its content. The UI shows both at the top of the memo: the status as a pill centred on the line below the header (together with the unread mark, if there is one), the questions in a box above the content. `questions` is a list, each entry one question as Markdown without a number: the page numbers them if there is more than one. An entry that starts with a number is refused, so that agents don't put a whole list into one. Below each question, "Reply" quotes it in the memo's composer, exactly as selecting all of it and pressing "Quote" would, and so without its number (the user's decision). An agent sets them with every write: a subagent must give `status`, and gives `questions` when it has some; omitting `questions` keeps them, an empty list removes them once they are answered. The control agent may give both too: a status for a result it places itself, and questions of its own. It also takes answered questions out, if no agent has anything left to do for them. Whether a memo has questions for the user, as told to the control agent, follows from the stored questions, so it cannot disagree with the memo. Memos from before have their status line in the content; the subagent prompt asks agents to remove it when they next change such a memo.

`edit_memo` changes parts of a memo, so that a small change does not cost the whole memo as output tokens again (measured on this project: subagent updates resent about twice the text they changed). It takes `edits`, a list of `{old, new}` replacements applied in order, each `old` occurring exactly once in the content (an empty `old` appends), plus optional `title` and `questions`. If an edit does not fit, nothing changes and the error names the edit. It takes no version: the app reads the memo, applies the edits and stores it with the version it read, retrying up to three times if the memo changes in between. A change the user made meanwhile therefore only gets in the way if it touched the replaced text. It returns the changed passages (`app/passage.go`), so that the agent need not read the memo again to check: each with its chapter and a little around it, long ones cut in the middle, about 6,000 bytes in all.

For tables, `edit_memo` takes `tables` (`app/table.go`, `internal/chapter/table.go`), a list of changes made after `edits`. Each names the chapter (`heading`) and has a small Markdown table (`merge`) whose cells go into the memo's table: rows are found by their first cell, columns by their header, both without markup. Columns that are missing are added, at the end or `after` one; missing rows only with `add_rows`; `drop_rows` and `drop_columns` remove. The table is the one in the chapter whose first column has the same header as in `merge`; if several have, the error lists them and the agent repeats the call with `table`, a number. The app doesn't guess from the rows, as a wrong guess would go unnoticed. A name that is unknown or occurs twice changes nothing. Only lines that change are rewritten, but rows with too few cells are filled up, so that a later column can't slip. The answer says what each entry did (`tables`), with the number of rows still empty in the columns named.

Editing by Markdown heading was considered and left out: most updates touched the status line and several places across sections.

`get_memo` takes an optional `since_version`, a version the agent has read or written. If title, content, status and questions have not changed since (`content_version` ≤ `since_version`), they are left out and `unchanged` is set; inputs are listed only if they were added after it. Each memo records `content_version`, the version at which one of those four last changed, and each input its memo's `version` once added. A memo whose `content_version` is unknown (0, last changed before the field existed) counts as changed; an input whose version is unknown counts as older, since the user's inputs reach the agent they are meant for in its prompt anyway.

To read a part of a memo (`mcpserver/read.go`), `get_memo` takes `heading` (one chapter with its sub-chapters, without the questions and inputs) or `outline` (the chapters with their lengths, and only the text before the first heading). A whole memo of 20,000 characters or more comes with its outline too, as `chapters`, which sorts before `content`: claude shows an agent only the beginning of a very long answer. A part counts as a read of the memo. `search_memos` returns up to three lines per memo that contain the query, with their chapters.

The control agent hears of them once, at the end of the subagent's turn, in the message the app sends it then anyway. Telling it after every change would cost a control-agent turn each, at a time when it cannot act on the work yet:

```
[result from agent 3f2a…, task "…"]
Memos changed:
- created 9c1d… "Balcony alternatives" (linked to 56cb…), waiting for user, with questions for the user: <summary>
- updated 1c68… "House parts", answer: <summary>

<the subagent's final text: remarks for the control agent>
```

- If it failed, the list follows the error. If the user cancelled it, the list is in the cancel message; if the control agent cancelled it, `cancel_agent` returns the list. Changes that come in after the cancel are reported when the turn ends.
- A subagent can only write during a turn; after a cancel its calls are refused.
- If the user leaves a suspended subagent stopped, the list is in the message that says so.
- A reset of the agents drops the list: nobody is told.
- Changed memos are marked unread as before. Who changed a memo, with its status after the change, is in the memo activity log, which the updates sidebar and the agent's tooltip show (see Memo activity).

## Web UI

The app renders the UI on the server with `html/template`. Templates and static files live in a `web` package and are compiled into the binary with `//go:embed`, so the app ships as a single binary.

### Styling

Styles use Tailwind CSS, built with the standalone `tailwindcss` CLI (a single binary, no npm), version v4.3.5 from the GitHub releases, checked against the release's `sha256sums.txt`. `scripts/tailwindcss` downloads it to `.tools/` (not in git; worktrees use the main checkout's) on its first run and runs it from there:

- A `go:generate` directive in the `web` package builds the stylesheet. The CLI scans the templates and writes only the classes they use:

  ```go
  //go:generate ../scripts/tailwindcss -i input.css -o static/app.css --minify
  ```

- `static/app.css` is committed, so `go build` works without the CLI. Only people who change styles need it, and they run `go generate ./...` before building.
- Class names must appear in full in the templates (and in any JS), because the CLI finds them by reading the files as text. `bg-blue-500` is found; a name put together at runtime from `bg-` plus a colour is not.
- Repeated markup, such as a memo's frame, is a named template (`{{define "memo"}}`), so its class list lives in one place.
- Memo content uses the typography plugin's `prose` class. The backticks it writes around inline code are turned off in `input.css`.
- Layout that utilities express poorly, such as canvas transforms or positions set by script, goes in plain CSS in `input.css`.
- The composers use Quill's own stylesheet (`static/quill/quill.bubble.css`), which is loaded before ours. Quill builds its elements itself, so the rules that fit them to our look are plain CSS in `input.css` too.
- **Light and dark mode** follow the operating system, or the "Appearance" switch in the settings:
  - `theme.ts` sets `data-theme` on `<html>`. It is a plain script in the head, so a dark page doesn't flash up white, and keeps the choice in the browser, for all ideas.
  - `input.css` gives Tailwind's colour variables dark values, turned around: low numbers get dark, high ones light. So classes need no `dark:` variant as a rule. Exceptions: white text on a hue from 700 up, and text in a 600.
  - `bg-surface` is the background of cards and panels, `bg-page` the one behind them. White stays white, so `bg-white` is wrong. Text on `bg-stone-900` is `text-surface`.
  - Code blocks are dark in both modes, so the colours of highlighted code are written out.
- `@source not "./static"` keeps the CLI from taking words in the generated scripts and in Quill for classes.

### Script

The browser scripts are TypeScript (settings and the list of files in `web/tsconfig.json`), compiled by the native `tsc` from TypeScript 7.0.2, with no npm or Node. `scripts/tsc` downloads the compiler from the npm registry to `.tools/` (shared by worktrees, like Tailwind's) on its first run and checks it against a SHA-512 pinned in the script.

- `markdown.ts`: turns what is in an editor into Markdown.
- `composer.ts`: the composers, see [Composers](#composers). It imports `markdown.ts`.
- `theme.ts`: light and dark mode. Not a module, see [Styling](#styling).
- `diagram.ts`: draws the Mermaid code blocks in memos as diagrams, see [Diagrams](#diagrams).
- `keep.ts`: the boxes that keep a heading and what follows it in the same column.
- `place.ts`: keeps what the user is reading in a memo in view when something moves the text.
- `wide.ts`: how far code blocks, images and tables may reach out of the text of a memo.
- `copy.ts`: the copy buttons of code blocks and headings, see [Copying code](#copying-code).
- `chapter.ts`: highlights the chapter that a link in a memo leads to, see Chapter links under [Memo activity](#memo-activity).
- `split.ts` and `area.ts`: the two areas of a memo that is split, see [Memo layout](#memo-layout).
- `table.ts`: the width of wide tables in a maximised memo, see [Memo layout](#memo-layout).
- `sort.ts`: sorts the tables in memos, see [Memo layout](#memo-layout).
- `selection.ts`: the buttons next to text selected in a memo, and next to a clicked highlight.
- `marker.ts`: the user's highlights in memos, see [Highlights](#highlights).
- `usermemo.ts` and `rawmarkdown.ts`: the editor of user memos, see [User memos](#user-memos).
- `newmemo.ts`: the card that *Add Memo* opens, see [Memo layout](#memo-layout).
- `trail.ts`: the trail of followed links and the browser's history, see The trail under [Memo activity](#memo-activity).
- `slide.ts`: slides the session bar in and out of view, see [Sessions and transcripts](#sessions-and-transcripts).
- `barlock.ts`: the lock of the session bar. Like `theme.ts`, it is not a module, so that a locked bar is there when the page shows.
- `wallpaper.ts`: the wallpaper in the settings, see [Memo layout](#memo-layout).
- `clip.ts`: the *Show all* of long inputs, results, notes, thoughts and tool calls in transcripts, see [Sessions and transcripts](#sessions-and-transcripts).
- `live.ts`: the idea page: live updates, moving, resizing and maximising memos, zooming and panning the canvas, and the session bar with its transcripts. It imports `composer.ts`, `diagram.ts`, `chapter.ts`, `copy.ts`, `table.ts`, `sort.ts`, `selection.ts`, `sidebar.ts`, `settings.ts`, `inactive.ts`, `slide.ts`, `badges.ts`, `usermemo.ts`, `newmemo.ts`, `trail.ts`, `clip.ts` and `wallpaper.ts`.
- `sidebar.ts` and `settings.ts`: the panels that open beside the session bar. `escapeCloses` in `settings.ts` says for both when Escape is for them.
- `inactive.ts`: the inactive agents in the session bar, which show while their runner's group is open (`data-open`).
- `badges.ts`: the height of the badges that show running agents while the session bar is out of view.
- `canvasmenu.ts`: the menu that a click on the canvas's background opens, with *Add Memo* and *Add Note to self*.
- `quill.d.ts`: types for the parts of Quill in use, written by hand.

How they are built and loaded:

- A `go:generate` directive in the `web` package checks the types and writes a `.js` file for each script to `static/`; on a type error it writes nothing and fails.
- The `.js` files are committed, so `go build` works without the compiler.
- There is no bundler: the scripts are native ES modules, which the browser loads by their imports.
- There are two libraries: the editor [Quill](https://quilljs.com) 2.0.3 and [Mermaid](https://mermaid.js.org) 12.4.1 for diagrams. Their prebuilt files are committed unmodified in `static/quill` and `static/mermaid`, each with a `README.md` that has its origin, its hash and the upgrade steps. Quill is loaded by a script tag of its own before the modules; Mermaid (5.7 MB) only by `diagram.ts`, once a page has a diagram.

Live updates and drag and drop use no library. Libraries for anything else, such as windowing, are not decided yet.

## Package `agents`

A package in the thoughttree module (import path `github.com/severinraez/thoughttree/agents`) for driving Claude Code sessions headlessly, by calling `claude -p` (through the `nclaude` launcher). It knows nothing about ideas or memos.

### Type `Config`

Settings fixed when a session is created and passed on every call:

- `AutoCompact`: context size near which `claude` compacts the conversation (`--autocompact`). The app sets 400k for subagents; the control agent rotates instead.
- `Tools`: built-in tool allow-list (`--tools`)
- `MCPConfig`: MCP server configuration (`--mcp-config`, always with `--strict-mcp-config`)
- `RequireMCP`: servers of `MCPConfig` without which a call ends with `ErrNoTools` (see [No agent without tools](#no-agent-without-tools))
- `ReportHelpers`, `MaxHelpers`, `MaxHelperDepth`: whether the session reports what its helpers do, and how many may run at once and how deep they may nest
- `AllowedTools`: pre-approved tools (`--allowedTools`)
- `AppendSystemPrompt`: role instructions (`--append-system-prompt`)
- `Dir`: working directory, which also decides where transcripts are stored

### Type `Session`

Stands for one Claude Code session, named by its session ID. Not generic: it deals only in JSON.

- **Send:** post a prompt to the session and get the assistant's answer as JSON matching a given JSON Schema.

  ```go
  func (s *Session) Send(ctx context.Context, prompt string, schema json.RawMessage) (json.RawMessage, Usage, error)
  ```

  Runs `claude -p --resume <id> --output-format stream-json --verbose --include-partial-messages --json-schema <schema> "<prompt>"` and returns the result's `structured_output`. With a nil schema, `--json-schema` is left out and the answer is the text `result`, returned as a JSON string.
- **New:** start a session with its first prompt. Like `Send`, it returns the answer and usage. The `*Session` takes the result's `session_id`.

  ```go
  func New(ctx context.Context, cfg Config, prompt string, schema json.RawMessage) (*Session, json.RawMessage, Usage, error)
  ```
- **Cancel:** `New`, `Send` and `Fork` stop the `claude` process when `ctx` is cancelled (send SIGINT, as Ctrl-C would). The session stays and can be resumed: the transcript keeps the interrupted turn's partial answer, and the next `Send` continues with the full history.
- **Fork:** branch the session into a new session ID, post a first prompt to the new session, and leave the original unchanged. Like `Send`, returns the answer as JSON matching the schema, and the exchange's usage.

  ```go
  func (s *Session) Fork(ctx context.Context, prompt string, schema json.RawMessage) (*Session, json.RawMessage, Usage, error)
  ```

  Runs `claude -p --resume <id> --fork-session --output-format stream-json --verbose --include-partial-messages --json-schema <schema> "<prompt>"`; the new `*Session` takes the result's `session_id`. The prompt is required: without one (no argument, `""`, or empty stdin, also with `--session-id <new-id>`) `claude -p` exits 1 with "Provide a prompt to continue the conversation." and writes no transcript.
- **Usage:** token usage.
  - For one exchange, returned by `Send` and `Fork`, from the JSON result's `usage` and `total_cost_usd`.
  - For the whole session, by summing `message.usage` over the session transcript (`~/.claude/projects/<cwd>/<session-id>.jsonl`), deduplicated by `message.id`. Reading the transcript does not add a turn to the session.

### Usage limits

`ReadLimits` returns how much of the account's 5-hour and weekly limits is used, and when they reset:

```go
func ReadLimits(ctx context.Context, cfg Config) (Limits, error)
```

It runs `claude -p --input-format stream-json` without a prompt and sends a `get_usage` control request on stdin. That takes about a second, uses no tokens and leaves no transcript. The limits belong to the account, so they include what is used outside the app. With an API key there are none.

### Callers

Callers own the Go types. They build the schema from a type (for example with `github.com/google/jsonschema-go`'s `jsonschema.For[T]`), marshal it, pass it to `Send`, and unmarshal the returned JSON into the type.

## v1 implementation

Decisions made for the first version. Where they differ from the sections above, this section wins.

### Packages

- `agents`: drives `claude -p` (see above). Knows nothing about ideas.
- `store`: ideas, memos and agent records on disk. Knows nothing about sessions or HTTP.
- `layout`: card sizes and where new memos go on the canvas. Only computes; shared by `app` and `web`.
- `app`: the orchestrator. Owns sessions, mailboxes, limits, prompts, rotation, and an event broker for live updates. Uses `agents`, `store` and `layout`.
- `mcpserver`: the MCP server over HTTP (`/mcp`), authenticated per agent by bearer token. Calls `app`.
- `web`: the UI. Defines the `web.Backend` interface it needs; `*app.App` satisfies it.
- `main`: flags and wiring. One HTTP server serves `/mcp` (with `/mcp/files/`) and the UI. The UI refuses requests from other websites that could change something (`http.CrossOriginProtection`).

### Flags

- `-ideas <dir>` (required): the ideas directory. Warn if it lies inside `-workdir`.
- `-workdir <dir>` (default `.`): the directory subagents work in.
- `-addr` (default `localhost:8080`).
- `-launcher <path>` (default `scripts/nagent`; if given, the app does not offer the setup, see `-runners`): runs `claude` for subagents inside a nono sandbox scoped to the workdir: `nagent <workdir> <claude args...>`. Empty means plain `claude` with its tools approved and no sandbox, for when the app itself runs in one. The control agent always runs plain `claude`: it has no built-in tools. Not used if `runners.json` gives the runner `host` a `claude` command.
- `-read-dir <dir>` (repeatable): a directory subagents may read but not write. Passed to them as `--add-dir`, named in their system prompt, and given to the launcher as `NONO_READ_DIRS` (colon-separated). The sandbox enforces read-only.
- `-max-subagents` (default 10), `-rotate-at` (default 250000).
- `-warm-handover-after` (default 55m; 0 turns it off), `-warm-handover-min` (default 50000 tokens of context).
- `-runners <file>` (default `~/.config/thoughttree/runners.json`): the runners subagents can run on besides this machine (see Runners). If the file is missing, the app asks once in the terminal whether to write one that runs `host` in claude's auto mode (`setup.go`). After a no, or without a terminal, it explains how to write the file and exits with status 1. It never changes an existing file. With `-launcher` it doesn't ask, and a missing file means only `host`; so does a default file the app may not read, as in the sandbox of `nthoughttree`; warnings about start/stop/connect paths inside a VM share are logged at start.
- `-migrate-to N`: migrate the ideas directory to schema version N and exit without starting the app (see Schema migrations). It still takes `-addr` first. `-force` lets a migration down lose data; it is only valid with `-migrate-to`.

### Storage layout

```
<ideas>/schema.json
<ideas>/quick-replies.json                                      (the quick replies of all ideas; missing: the default)
<ideas>/wallpapers.json                                         (the wallpaper of all ideas and the uploaded images; missing: the dots)
<ideas>/wallpapers/<image-id>.<png|jpeg|webp>
<ideas>/.migrations/backup-v<from>-to-v<to>-<time>/
<ideas>/<idea-id>/idea.json
<ideas>/<idea-id>/layout.json
<ideas>/<idea-id>/unread.json
<ideas>/<idea-id>/bookmarks.json
<ideas>/<idea-id>/looks.json
<ideas>/<idea-id>/highlights.json
<ideas>/<idea-id>/drawn.json                                     (what the browser told at the last reset of the layout)
<ideas>/<idea-id>/activity.jsonl
<ideas>/<idea-id>/reads.jsonl
<ideas>/<idea-id>/inputs.jsonl
<ideas>/<idea-id>/memos/<memo-id>.json
<ideas>/<idea-id>/user-memos/<memo-id>.json                     (the user's own memos; nothing for agents reads them)
<ideas>/<idea-id>/images/<image-id>.<png|jpeg|gif|webp>
<ideas>/<idea-id>/files/<file-id>-<name>
<ideas>/<idea-id>/agents/<agent-id>.json
<ideas>/<idea-id>/transcripts/<agent-id>.jsonl
<ideas>/<idea-id>/helpers/<agent-id>/<helper-id>.json          (its record, see HelperRecord)
<ideas>/<idea-id>/helpers/<agent-id>/<helper-id>.jsonl         (its transcript)
<ideas>/<idea-id>/instructions/<id>.json                       (what agents' sessions were told, see AgentRecord.Instructions)
<ideas>/<idea-id>/cli/<session-id>.json                        (a CLI session of the user, see CLI sessions)
<ideas>/<idea-id>/dropped/<time>/agents/<agent-id>.json        (after a reset of the agents)
<ideas>/<idea-id>/dropped/<time>/transcripts/<agent-id>.jsonl
<ideas>/<idea-id>/dropped/<time>/helpers/<agent-id>/...
```

IDs are 8 random lowercase hex characters. Files are written atomically (temp file, then rename). The types are in `store/types.go`.

`store` API (all methods safe for concurrent use; missing things return an error wrapping `store.ErrNotFound`):

```go
func Open(dir string) (*Store, error)                                 // migrates up to the latest schema version first
func Migrate(dir string, to int, force bool, logf func(format string, args ...any)) error // ErrSchemaTooNew if the folder is newer than this build
func (s *Store) Ideas() ([]Idea, error)                               // oldest first
func (s *Store) CreateIdea(title string) (Idea, error)
func (s *Store) UntouchedIdea(r IdeaRunners) (idea Idea, created bool, err error) // the untitled idea nothing was done with, or a new one
func (s *Store) TitleIdea(ideaID, title string) (bool, error)          // only if it is untitled
func (s *Store) Idea(id string) (Idea, error)
func (s *Store) Memos(ideaID string) ([]Memo, error)                  // oldest first
func (s *Store) Memo(ideaID, memoID string) (Memo, error)
func (s *Store) CreateMemo(ideaID string, m Memo) (Memo, error)       // sets ID, Version, Created, Updated
func (s *Store) UpdateMemo(ideaID string, m Memo) (Memo, error)       // sets Version, Updated; ErrConflict if m.Version is not the stored one
func (s *Store) Layout(ideaID string) (Layout, error)                 // memo ID → position and size
func (s *Store) SetPosition(ideaID, memoID string, p Position) error  // does not change the memo's version
func (s *Store) SetSize(ideaID, memoID string, size Size) error       // neither does this
func (s *Store) SetLayout(ideaID string, l Layout) error              // replaces all positions and sizes
func (s *Store) Drawn(ideaID string) (Drawn, error)                   // columns and heights of the cards at the last reset of the layout
func (s *Store) SetDrawn(ideaID string, d Drawn) error
func (s *Store) Bookmarks(ideaID string) ([]string, error)            // IDs of the bookmarked memos, in the order they were bookmarked
func (s *Store) SetBookmark(ideaID, memoID string, on bool) (bool, error) // does not change the memo's version; reports whether anything changed
func (s *Store) Looks(ideaID string) ([]string, error)                // IDs of the memos the user marked as "have a look"
func (s *Store) SetLook(ideaID, memoID string, on bool) (bool, error) // like SetBookmark, but an archived memo can lose the mark
func (s *Store) Highlights(ideaID string) (Highlights, error)         // the user's highlights, by memo ID
func (s *Store) ChangeHighlights(ideaID, memoID string, add *Highlight, remove []string) (bool, error) // does not change the memo's version; reports whether anything changed
func (s *Store) Unread(ideaID string) (Unread, error)                 // memo ID → change by an agent the user has not seen
func (s *Store) MarkUnread(ideaID string, m Memo, isNew bool) error   // does not change the memo's version
func (s *Store) MarkSeen(ideaID, memoID string, version int) (bool, error) // keeps a later change unseen; reports whether anything changed
func (s *Store) LinkMemos(ideaID, a, b string) error                  // on both memos, idempotent
func (s *Store) UnlinkMemos(ideaID, a, b string) (bool, error)        // from both memos; false if not linked; refuses archived memos
func (s *Store) NoteLinkChange(ideaID, a, b string, linked bool) error // a link the user made or removed, to tell the control agent; cancels an opposite one
func (s *Store) TakeLinkChanges(ideaID string) ([]LinkChange, error)  // returns and forgets the noted link changes
func (s *Store) ArchiveMemo(ideaID, memoID, by string) (bool, error)  // by: ArchivedByUser or an agent ID; marks the memo and its links on both sides; raises the versions of all memos it writes; idempotent, false if it was archived already
func (s *Store) UnarchiveMemo(ideaID, memoID string) (bool, error)    // clears ArchivedAt/By, sets UnarchivedAt, unmarks its links to memos that are not archived; raises the versions of all memos it writes; false if it was not archived
func (s *Store) SetArchiveToldAt(ideaID string, t time.Time) error    // up to which archive time the control agent has been told
func (s *Store) RenameIdea(ideaID, title string) (bool, error)         // false if unchanged; refuses an empty title
func (s *Store) QuickReplies() ([]string, error)                      // of all ideas; DefaultQuickReplies until they are set
func (s *Store) SetQuickReplies(replies []string) (bool, error)       // stored as given; false if unchanged
func (s *Store) Wallpapers() (Wallpapers, error)                      // of all ideas: the uploaded images, the one shown and its brightness; All adds the built-in ones
func (s *Store) AddWallpaper(title string, data []byte) (Wallpaper, error) // and shows it; ErrWallpaperType or ErrWallpaperSize if refused
func (s *Store) SetWallpaper(name string, brightness int) (bool, error) // "" for the dots; false if unchanged
func (s *Store) RepeatWallpaper(name string, on bool) (bool, error)   // repeated at its own size, or filling the window; false if unchanged
func (s *Store) DeleteWallpaper(name string) error                    // the dots come back if it was shown
func (s *Store) WallpaperImage(name string) (Image, error)            // media type and data
func (s *Store) SetIdeaRunners(ideaID string, r IdeaRunners) (bool, error) // allowed runners and default, stored unchecked; false if unchanged
func (s *Store) SetIdeaInstructions(ideaID, instructions string) (bool, error) // the user's Markdown for the control agent; false if unchanged
func (s *Store) SetSubagentInstructions(ideaID string, in SubagentInstructions) (bool, error) // the user's Markdown for the subagents on some or all runners; without an ID it is added
func (s *Store) DeleteSubagentInstructions(ideaID, id string) (bool, error) // false if there is none
func (s *Store) NoteSettingChange(ideaID, setting string) error       // SettingRunners or SettingInstructions, to tell the control agent
func (s *Store) TakeSettingChanges(ideaID string) ([]string, error)   // returns and forgets the noted setting changes
func (s *Store) AddInput(ideaID, memoID string, in Input) (Input, error) // memoID "" adds to the idea; sets ID, Time
func (s *Store) SearchMemos(ideaID, query string) ([]Memo, error)     // case-insensitive substring of title or content
func (s *Store) AddImage(ideaID string, data []byte) (name string, err error) // ErrImageType or ErrImageSize if refused
func (s *Store) Image(ideaID, name string) (Image, error)             // media type and data
func (s *Store) AddFile(ideaID, name string, data []byte) (stored string, err error) // ErrFileSize if refused
func (s *Store) File(ideaID, name string) ([]byte, error)             // name as AddFile returned it
func (s *Store) DeleteFile(ideaID, name string, tell bool) error       // tell: noted for TakeDeletedFiles
func (s *Store) CanvasMemos(ideaID string) ([]Memo, error)            // Memos and the user memos, for the web UI and the layout only
func (s *Store) UserMemo(ideaID, memoID string) (UserMemo, error)
func (s *Store) CreateUserMemo(ideaID string) (UserMemo, error)       // an empty one
func (s *Store) SaveUserMemo(ideaID, memoID string, version int, title, content string) (UserMemo, error) // ErrConflict if version is old
func (s *Store) SetUserMemoArchived(ideaID, memoID string, on bool) (bool, error)
func (s *Store) LinkUserMemo(ideaID, a, b string, on bool) (bool, error) // stored on the user memo only; ErrNotFound if neither is one
func (s *Store) TakeDeletedFiles(ideaID string) ([]string, error)     // for the control agent, once
func (s *Store) Agents(ideaID string) ([]AgentRecord, error)          // oldest first
func (s *Store) Agent(ideaID, agentID string) (AgentRecord, error)
func (s *Store) SaveAgent(rec AgentRecord) (AgentRecord, error)       // sets ID and Created if empty, Updated always; returns the saved record
func (s *Store) AppendTranscript(ideaID, agentID string, e TranscriptEntry) error
func (s *Store) AppendActivity(ideaID string, a Activity) error       // sets Time if empty
func (s *Store) Activities(ideaID string) ([]Activity, error)         // oldest first; none before the file existed
func (s *Store) AddRead(ideaID string, r MemoRead) (bool, error)      // false if the agent or helper opened the memo before
func (s *Store) Reads(ideaID string) ([]MemoRead, error)              // oldest first; none before the file existed
func (s *Store) AddCLIKey(ideaID, name, hash string) (CLIKey, error)  // Idea.CLIKeys; only the key's hash is stored
func (s *Store) SetCLIKeyDir(ideaID, keyID, dir string) error         // where the latest session with the key ran
func (s *Store) RenameCLIKey(ideaID, keyID, name string) error        // not the KeyName of its sessions
func (s *Store) RemoveCLIKey(ideaID, keyID string) error
func (s *Store) SetCLIToldAt(ideaID string, t time.Time) error        // up to when the control agent knows what CLI sessions changed
func (s *Store) SaveCLISession(c CLISession) (CLISession, error)      // sets ID and Created if empty
func (s *Store) CLISessions(ideaID string) ([]CLISession, error)      // oldest first
func (s *Store) RemoveCLISession(ideaID, id string) error
func (s *Store) Transcript(ideaID, agentID string, offset int64) (entries []TranscriptEntry, next int64, err error)
func (s *Store) SaveHelper(ideaID string, h HelperRecord) error
func (s *Store) Helpers(ideaID, agentID string) ([]HelperRecord, error) // oldest first
func (s *Store) AppendHelperTranscript(ideaID, agentID, helperID string, e TranscriptEntry) error
func (s *Store) HelperTranscript(ideaID, agentID, helperID string, offset int64) (entries []TranscriptEntry, next int64, err error)
func (s *Store) SetResetting(ideaID string, on bool) error            // Idea.Resetting
func (s *Store) SaveInstructions(ideaID string, in Instructions) (id string, err error) // stored once
func (s *Store) Instructions(ideaID, id string) (Instructions, error)
func (s *Store) ArchiveAgents(ideaID string) (dir string, err error) // moves agents/, transcripts/ and helpers/ to dropped/<time>/

func (m Memo) Archived() bool                  // ArchivedAt is set
func (m Memo) LinkIDs(archived bool) []string  // IDs of linked memos, archived links only if archived

func RunnerOrHost(name string) string          // "" means HostRunner ("host") on ideas, memos, inputs and agent records
func (r IdeaRunners) AllowedOrHost() []string  // [host] if none stored
func (r IdeaRunners) DefaultOrHost() string    // host if none stored

func CheckImage(data []byte) error // whether AddImage would refuse data
func ImageTypes() []string         // the media types an image may have
func CleanFileName(name string) string // only ASCII letters, digits, ".", "-" and "_"
```

### Schema migrations

The ideas folder has a schema version, in `<ideas>/schema.json`: `{"version": N}`. A folder without the file is at the latest version if it holds no idea folders, and at version 0 (the format from before versions) otherwise; the file is then written. A build that finds a version newer than it knows, or a field in `schema.json` it doesn't know, stops with an error (`store.ErrSchemaTooNew` for the version) and touches nothing. Builds from before schema versions have no such check.

The migrations are an ordered list in `store/migrate.go`: `migrations[i]` takes the folder from version i to i+1 with `up`, and back with `down`. The latest version is the length of the list. Adding a schema change means appending a migration; existing ones never change.

`store.Migrate(dir, to, force, logf)` runs the steps one at a time, in either direction. Before the first one it copies the folder (without `.migrations`) to `<ideas>/.migrations/backup-v<from>-to-v<to>-<UTC time>/`. Nothing deletes backups; restoring one means copying its contents back over the folder by hand. Before each step it writes `step_to` into `schema.json` (`{"version": 2, "step_to": 3}`), and after it the new version without `step_to`. A step that fails or is cut off therefore leaves `step_to` behind, and the next `Migrate` runs that step again before going on.

- `Open` migrates up to the latest version, so a newer build brings the folder up on its own. An interrupted up step is finished there.
- An interrupted down step makes `Open` refuse: the app does not start until `-migrate-to` is run again.
- To go back to an older build: run the current build with `-migrate-to <old version>` (and `-force` if it says so), then start the old build.

Rules for writing a migration:

- Work on raw JSON (`map[string]any`, `json.RawMessage`), never on the current `Memo`, `Idea` or other types. Those keep changing; a migration has to keep doing exactly what it did when it was written.
- Be idempotent per file: running a step again on a file it already converted leaves the file as it is. That is how an interrupted step is recovered.
- Write files with `writeFile`/`writeJSON`, which are atomic.
- Give both `up` and `down`.
- A `down` that would lose data refuses with an error saying what would be lost and that `-force` accepts it, unless `force` is set. It decides before writing anything: scan every file first, then convert, so a refusal never leaves the folder half converted.
- Test it on a folder in the old format, in both directions, and run it twice.

### Memo versions

Memos use optimistic locking. Every stored change to a memo (update, link, user input, archiving it or a memo linked to it) raises its `version` by one. `update_memo` names the version it is based on; if the memo is at another version, the store changes nothing and returns `store.ErrConflict`, and the agent is told to read the memo again, reconcile and retry. Links and inputs only append, under the store's lock, so they need no version. Memos stored before versions existed count as version 0.

Archiving a memo raises the versions of its neighbours too, because it marks their links. `app.UpdateMemo` passes the whole memo back to the store, links included, so an update based on a neighbour as it was before the archiving would otherwise undo the mark; with the raised version it gets `ErrConflict` instead.

### Archived memos

- A memo's `archived_at` is when it was archived, and `archived_by` who did: `"user"` (`store.ArchivedByUser`) or the ID of the control agent that did; both fields are missing while it is not archived. `unarchived_at` is when the user last restored it, missing if never; it is an optional field that old folders simply lack, so it came without a migration (a build from before it ignores it, and only the note to the control agent would miss a restore). The same holds for a memo's `status`, `questions` and `content_version`, and an input's `version` (see Status, questions and partial edits); a build from before them would drop them when it rewrites a memo. Links are records, `{"id": ..., "archived": true}`, stored on both memos as before; archiving a memo marks each of its links on both sides.
- Migration 1, "links as records" (`store/migrate_links.go`), brings older folders over: up turns each string in a memo's `links` into `{"id": ...}`. Down turns link records back into ID strings and removes `archived_at` from memos and `archive_told_at` from `idea.json`; if any memo is archived it refuses without `-force`, since the archive would be lost.
- Migration 2, "archived by" (`store/migrate_archived_by.go`): up sets `archived_by: "user"` on every archived memo without one, since until then only the user could archive. Down removes `archived_by`; if a memo was archived by an agent it refuses without `-force`, since it would then look as if the user had archived it.
- Migration 4, "questions as a list" (`store/migrate_questions.go`), of all memos: up turns the text in `questions` into a list. A text that is nothing but one Markdown list gives a question per item, with what is indented below it; any other text stays as it is, as one question. Down joins the questions into one numbered list, which loses nothing.
- Migration 5, "no status options" (`store/migrate_status.go`): up turns the former memo status `options` into `waiting for user`, on memos, in `activity.jsonl` and in the `changes` of agent and helper records. Down does nothing, since older builds know `waiting for user`; which memos had `options` is only in the backup.
- The store refuses every change to an archived memo with `store.ErrArchived`: `UpdateMemo`, `LinkMemos` (either side), `AddInput`, `SetPosition`, `SetSize`. Reading still returns it; filtering is up to the callers. Its frame stays in `layout.json`, unused.
- The app refuses `update_memo`, `link_memos`, `create_memo` with an archived memo in `link_to`, `spawn_agent` with an archived `memo_id`, and the user's input on it, with an error that tells the agent the memo is archived. Subagents already working on it go on; their results reach the control agent as usual.
- `App.ArchiveMemo` is the user's way (the Archive button). `App.ArchiveMemos`, behind the `archive_memos` tool, is the control agent's: it checks all IDs first, so an unknown ID archives nothing; it skips duplicates, returns the memos it archived and those that were archived already, and records the agent's ID as `archived_by`. A store error partway names the memos archived before it. Neither is blocked while agents are being reset or the app is stopping. Both clear each memo's unread mark and publish one event per call.
- The control agent's prompt allows archiving only when the user asked for it, but then right away, without asking for confirmation (the user's decision). If choosing the memos takes judgment, a subagent draws up the list first. The control agent writes no memo to confirm the archiving (the user's decision): the archive sidebar already shows what was archived, when and by whom.
- The page leaves out archived memos and does not draw archived links, but a card lists its links to archived memos among its link chips, faded and struck through. Clicking one there posts to `POST /ideas/{id}/memos/{memo}/unarchive` (`App.UnarchiveMemo`): the store unarchives the memo and its links to memos that are not archived, the app drops its old frame and places it like a new memo (under the first linked memo on the canvas, `layout.Place`), and the page shows it (as `data-jump` does, see Showing a memo) once the update has drawn it. There is no confirmation: it is easily undone by archiving again. Agents cannot unarchive; there is no tool for it.
- Each card has an Archive button in its header, which asks for confirmation and posts to `POST /ideas/{id}/memos/{memo}/archive`; the update that follows removes the card.
- The control agent is told with its next prompt, without a turn being started for it: `promptLocked` appends a note listing the memos the user archived after the idea's `archive_told_at`, oldest first, and a second note listing the memos the user restored after it (`unarchived_at`) (memos a control agent archived are left out: it knows, and a successor has its summary), and moves `archive_told_at` to the latest time listed (not to now, so a memo archived meanwhile comes with the following prompt). The marker is on the idea, so a successor is not told again what its predecessor heard, but is told about memos archived while no control agent ran. Subagents are never told, nor is a control agent asked to finish work, which would only pass it on.

### Links by the user

- **Linking:** a memo shows a connector dot on each edge where links meet it (left and right at the title, top and bottom in the middle) while it is hovered. Dragging a dot draws a link to the pointer; over another memo, anywhere on it, the link snaps to that memo and is drawn as it will be (`connect`), and the memo is outlined. Memos already linked, and the memo itself, are dimmed and refused ("Already linked"). Dropping on a memo posts `POST /ideas/{id}/memos/{memo}/link` with `to` (`App.Link`). Dropping on the background opens the menu of the canvas there, to add a linked memo (see *Add Memo* below and [User memos](#user-memos)); the drawn link stays until the menu closes. Dropping elsewhere or Escape cancels. Live updates wait during the drag, and the view scrolls at its edges as when moving a memo. The dots are hidden on a maximised memo.
- **Link lines** (`input.css`, `live.ts`): solid, grey between memos and blue to agent memos, stronger and with a light edge on a wallpaper. A small dot on a memo's edge marks where links end, as a line may also pass behind a memo. It is the connector of that edge at rest (`markEnds`), and becomes the larger one to drag while the memo is hovered. Pointing at a memo turns its links green and fades the others (`data-lit`); red stays for the link that unlinking would remove.
- **Unlinking:** hovering a link on the canvas (a wider invisible copy of the path, `data-hit`) marks it red and shows an × in its middle; a link chip in a memo shows an × while it is hovered or focused, and always on touch screens (`pointer-coarse`), and hovering that × marks the link too. Clicking either posts `POST /ideas/{id}/memos/{memo}/unlink` with `to` (`App.Unlink`, `store.UnlinkMemos`), which removes the link from both memos and raises their versions. Links of archived memos cannot be removed: they are kept to restore the memo with.
- After either, a toast at the bottom of the canvas names the two memos, says the control agent hears of it with its next message, and offers Undo for 8 seconds (the opposite request). A newly linked memo flashes.
- **Telling the control agent:** the app notes each change in the idea's `link_changes` (`store.NoteLinkChange`); a change that undoes a noted one cancels it, so an undone link or a link made and removed again before the next prompt is not told. `promptLocked` appends `[note from the app: links]` with the linked and the unlinked pairs (ID and title) and empties the list (`store.TakeLinkChanges`). Like the archive note, it is on the idea, so a successor hears what nobody was told yet; no turn is started for it, and subagents are not told. Links agents make are not noted. `link_changes` is an optional field of `idea.json`, so it came without a migration.

### Memo layout

Positions and sizes are stored per idea in `layout.json` (memo ID → x, y and, once resized, w, h in pixels), apart from the memos, so that moving or resizing a memo does not change its version. Memos go in columns, at most `layout.Columns` (9), which fits a 4K screen at 100% zoom; after a reset of the layout, at most as many as fitted into the window then. Archived memos take up no room. Memos without a stored position are placed when the app starts.

**Placeholders** (`app/placeholder.go`, `store.Memo.Placeholder`) are memos that are still empty: they stand where the user wants the result of an input. Only the app creates them, and agents fill them in (the user's decision; before, a placeholder was only a place in the layout). Otherwise they are memos like any other: the user can drag, link, unlink and archive them, and write on them.

- **The flag only goes from on to off.** `store.UpdateMemo` takes it away with the first content or question, and refuses to set it. So an agent can't forget it, and an outline is enough (the user's decision). A title or status alone leaves it. For the user, the memo counts as new only then: `Created` is set to that time, the unread mark says "new", and the activity is `created` (`writeMemo`).
- **Add Memo** creates one at once (`App.startMemo`), with the input on it, where the user asked for it (`InputOptions.At`). Its title is the start of the input until an agent gives another.
- **A message to the control agent** gets one only once the control agent passes it on with `result_in: new` (`giveResultLocked`; the user's decision), as it may as well be about something else. The input stays on the idea; `Memo.For` names the inputs of a placeholder that are not on it, and the card shows them as its starters. So does a new memo for an input on another memo, and that one is linked to the other (`memo_id`, or else the memo the input is on). An input that has a placeholder already gets no second one, unless another agent is to fill that in. Without inputs, none is created.
- **`result_in`** on `spawn_agent` and `send_to_agent` (required) is the ID of a memo, `new` or `none`. The message holds the memo (`Message.ResultMemo`), by which the page knows what is worked on.
- **The subagent** has no general rule about placeholders (the user's decision). If its result goes into one, the app adds `[note from the app: fill in the placeholder]` to the message (`fillNote`), again with each addition until there is content. It names the memos linked to it. If the user started it from a memo (see below), it says to read that first (`Memo.StartedFrom`, which goes with the flag). The header of an input on one says `on placeholder memo …`.
- **No duplicates:** `create_memo` for an input whose placeholder is still empty is refused, naming the memo (`checkPlaceholder`). A subagent that was told where its results go is only held to that, as an input can have several memos. With `from_result`, the text goes into the placeholder instead. Agents see the flag in `get_idea`, `get_memo` and `search_memos`.
- As `update_memo` has no `link_to`, a subagent may link the memo that its result goes into with `link_memos`.
- **Work that ends without a result** leaves the placeholder, with its inputs. Its pill says "no agent working"; while there is one, "working", or "paused" if it is suspended. Only the user archives it, or the control agent if the user asks.
- **The card** is that of a memo (`data-empty-memo`), dashed, without text. Its inputs say whether the agent has read them (`web/placeholder.go`), and its composer always shows. As it is the memo's own, a draft in it stays when the content arrives.
- Migration 6, "placeholders as memos" (`store/migrate_placeholders.go`), turns the placeholders that are open in an older folder (`new-<input ID>` in `layout.json`) into such memos. The inputs stay on the idea. Down takes the marks away, so that empty ones become ordinary memos without content; if there are any, it refuses without `-force`.

**Add Memo** (`newmemo.ts`) is the first entry in the menu on the background (the user's decision). It opens a dashed card with a composer, in which the user writes what the memo should be about, at the free place nearest to the click (`GET /ideas/{id}/free-place`, `App.FreePlace`). Only the browser knows of the card until it is sent: an empty one closes with Escape or a press elsewhere, one with text only with its ×, which asks first. The placeholder then takes the card's place. If that is beyond the start of the canvas, where nothing can be scrolled to yet, the card waits at the edge.

A link dropped on the background opens the same menu (the user's request), which then names the memo it comes from. The link is drawn to the card, like any other (the user's decision), and sent along as `link_to`. The app links the two when it creates the placeholder, before any agent hears of it. If the link comes from a user memo, only that memo has it, and no message, tool or error tells an agent: a link that fails is only logged.

The app places a memo when it is created or restored from the archive (`layout.PlaceNew`). Without links it goes to the first free place in reading order from the top left; if memos were dragged above or left of position 0, from the first row and column that are not beyond them. Linked to others, it goes to the place nearest to them that is free of the cards of its own group (the group of the first memo it links to). Other groups in its way are pushed down, each as a whole, and may push further ones; nothing moves up or sideways. A group is in the way if its bounding box now meets that of the group that grew or of one that moved. If the user had put two groups into each other's bounding boxes before, only cards that would overlap count, so that their arrangement is not torn apart. Agent memos make room in the same way.

Cards are 320 pixels wide and as high as their content, up to 440; longer memos scroll. A memo the user resized has a fixed width and height instead, at least 200 by 140 (one stored lower, from when the least was 120, is drawn at 140). `layout` holds these sizes, and `web` passes them to the page.

The user moves a memo by dragging its header; Escape cancels. The script moves the card and its links, then posts the position to `web`, which calls `MoveMemo` in `app`. Live updates wait until the drop is stored. Memos may overlap. "Reset layout" drops all positions and sizes and lays out the memos that are not archived (`ResetLayout`, `layout.Rings`): each group of memos linked to each other in rings around its most central memo, the groups moved together from the top left.

The canvas grows in all four directions with the memos dragged there. To the left and upwards, a memo's stored x or y is negative, and the other memos keep theirs. The page has how far the canvas reaches left and up beyond 0 in `--canvas-left` and `--canvas-top` (the leftmost and the topmost memo that are not archived decide), and `input.css` moves all that lies on the canvas right and down by them. While the canvas grows that way, the script scrolls by as much, so that nothing jumps; an update that changes them does the same (`keepView`). If the outermost memo is moved back in, the canvas shrinks back, to 0 at most, but not while the room is in view: that goes with the first update after the user has scrolled away, or a reload.

Each step of a drag must be cheap on a canvas with many long memos, or moving and resizing lag. So the custom properties that a drag changes (`--x`, `--canvas-w` and so on) are registered in `input.css` as not inherited: else every step restyles all that is in the memo, or on the canvas. An element further down that needs `--canvas-left` or `--canvas-top` must be listed there. The minimap changes its shapes in place instead of replacing them, as new elements make the browser check the `:has()` rules for the whole page. A memo being moved has a layer of its own (`will-change`).

"Reset layout" works at once, without asking (the user's decision). The canvas then scrolls to the top left; after "Reset layout, keep sizes" only to the left, and stays scrolled down as far as it was, or to its end if it got shorter (the user's decision), as the memos often move only a little then. The toast offers Undo for 15 seconds, longer than for links, as one has to look around first. `ResetLayout` returns the layout before, the page keeps it, and Undo posts it to `POST /ideas/{id}/layout` (`SetLayout`) and scrolls back. So the server keeps nothing for it, and once the toast is gone, or the page is reloaded, the old layout is lost. Undo restores everything as it was: a memo moved since the reset goes back too, one created since is placed like a new one, and archived ones are left out. A reset that changes nothing returns nil: then the toast of a reset just before stays, so that a second click doesn't take away its Undo; otherwise it says that the memos are already arranged. There is one toast (`toast` in `live.ts`), so linking memos meanwhile replaces it.

**Keeping the sizes:** "Reset layout, keep sizes" is a second way (`ResetLayout` with `keepSizes`, `layout.KeepSizes`), the user's design:

1. For any two cards of a group, note which is left of and which above the other. Cards that lie diagonally keep both; of cards that overlap, the direction counts in which they overlap less.
2. Neighbours in the same group get the same height (side by side) or width (above each other) if theirs differ by at most 30 pixels: the larger one. Cards that were never resized stay as they are, but others take their width.
3. Each group is closed up: its cards go as far left and up as what was noted allows. As each pair has at least one relation, no cards overlap afterwards.
4. The groups are ordered and moved together as in the other reset (`inOrder`, `pack`).

Bookmarks only order the groups, as the order within them is the user's. A group may be wider than the window. A memo gets room for the agent memos stacked under it. A second reset can still move cards, as they have other neighbours after the first.

An arrow next to the button opens a menu with both ways. The button does what was chosen last, and shows its icon. `live.ts` keeps the choice in `localStorage`, for all ideas together. The page has a button for each, of which `data-keep-sizes` on an element around them shows one, so that updates, which replace them, don't matter. The menu is outside of what they replace, so it stays open.

The groups with bookmarked memos go first, the others follow by the latest `Updated` time of their memos, newest first. That is the time the cards show: links and archiving a linked memo count, inputs alone do not. Agent memos do not count, and do not join groups: a handover memo may link everything an agent worked on. Each belongs to the group of the first memo it links to. A group is laid out by itself, agent memos included, so that no card of another group is inside its bounding box. `pack` then moves the groups together, in order: each comes in at the right edge, below all before it, and goes up and left until others are in its way, but no higher than the top of the one before it. A group of several memos has nothing beside it (the user's decision): it goes below all before it, and those after it go below it. Only single memos, with or without agent memos under them, are side by side, in rows between those groups. This takes more room than filling every gap, but keeps the order from top to bottom. It holds for the reset only: a memo that is later linked to a single one goes near it, so the two may stand beside other single memos until the next reset. The gaps between groups are the same as those between cards. Within a group, a row is as high as its highest card. The server does not know how high the browser draws a card, so `live.ts` measures the cards when the button is pressed and sends their heights with the form (`heights`); a card without one counts as 440 high. A card that grows later may therefore reach over the one below it, until the next reset. The form also has the `width` of the canvas that the window shows at the current zoom, from which `layout.Fit` gets the number of columns, so that the canvas need not scroll sideways. Another window or zoom changes nothing until the next reset.

The columns and heights are kept in `drawn.json` (`store.Drawn`) to place new memos with, since agents create them when no browser may be open. A height counts only while the memo has the same `ContentVersion`; after that, and for new memos, a card counts as 440 high.

The bookmark button in a memo's header sets or removes its bookmark (`POST /ideas/{id}/memos/{memo}/bookmark`); a green ribbon left of the title marks a bookmarked memo. A bookmark moves nothing by itself. "Reset layout" puts the groups with bookmarked memos first, from the top left, in the order of the bookmarks. In such a group the first bookmarked memo is at the top left, the other bookmarked ones are close to it, and the rest are around them. Bookmarked memos are not taken out of their groups: their links would run behind unrelated memos, which then look linked. For the same reason a place costs more in `layout.Rings` if a link would run behind a card there (`behind`, which follows the curve of `connect` in `view.go`). Bookmarks are stored per idea in `bookmarks.json`, a list of memo IDs, apart from the memos, so that they do not change a memo's version. An archived memo keeps its bookmark for when it is restored. Agent memos have no bookmark button, and agents are not told of bookmarks.

The eye button next to it marks a memo as "have a look", a reminder for the user to come back to it (`POST /ideas/{id}/memos/{memo}/look`); a pink ribbon right of the place of the green one shows it. So the margin left of the title holds what the user set, and the pills below the header what the agents and the app say (the user's decision). Unlike the unread mark, it stays when the memo is clicked or changed, until the user removes it with the button; archiving the memo removes it too. "Reset layout" ignores it. In the minimap a marked memo has a pink outline, unless it is unread. The marks are stored like bookmarks, in `looks.json`. Agent memos have no such button, and agents neither set the mark nor are told of it.

Dragging the grip in a memo's bottom right corner resizes it. This is the same gesture in `live.ts` with the same rules; only what it changes and where it is posted differ (`ResizeMemo`). Also, the canvas scrolls at an edge of the view only once the pointer has moved towards that edge: the grip is often near one to begin with, and the memo must not grow by itself.

A memo's header is always two lines high. The title takes up to both; the pills with the status and the unread mark lie on the line below. The buttons (contents, columns, split, copy, bookmark, have a look, archive, maximise) lie over the end of the first line, only while the memo is hovered, one of them has the keyboard's focus or the copy menu is open (`.memo-actions` in `input.css`), so they take no room from the title and never cover the marks. Without a mouse (`hover: none`) they stand beside the title all the time.

A memo's composer shows on the memo focused last, on a memo with an unsent draft (`data-draft`, set by `composer.ts`), on one that files are dragged over (`data-file-over`), and on a hovered one. It lies over the bottom of the card, so showing it neither resizes the card nor moves its text. `live.ts` measures it (`--bar-*`): it leaves the scrollbars free, and while it shows, the text scrolls further by what it covers, so that the end can be read. A text that fits but for its width (`data-fits="wide"`) has room below it all the time instead. A card that was not resized is at least 170 pixels high, which leaves a line of text above it. A long draft that would reach the header reaches out of the card below instead. Focused last is the memo that was pressed anywhere, that the focus moved into, or that a chip showed; it keeps the mark (`data-focused`, set by `live.ts`) until another memo gets it. It is gone after a reload. A maximised memo always shows its composer, below the text; maximising clears the mark, so after shrinking no memo is focused.

A button in a memo's header maximises it over the canvas, but for a margin of 4 px; the button or Escape shrinks it again, but not Escape in an editor. Text keeps a readable width, while images, code and tables may grow to the width of the memo. If its text has more columns than fit, the left and right arrow keys scroll by one column, except in a field, a menu, a transcript or a table that scrolls sideways itself. This is only in the browser and is gone after a reload. Each memo is a stacking context of its own (`isolation` in `input.css`), so the pills and buttons of one never show through a memo in front of it.

A memo can be split into a left and a right area (`split.ts`, at the user's request), as a card on the canvas and maximised, which show the whole text each and scroll separately. This is for two places that are far apart; columns show one stretch of text.

- **Room:** a memo can be split from a width of about 650 px, which gives each area at least 320 px, the width of a card that was never resized. The user asked for a sensible size instead of only maximised memos. The same width is the least the divider leaves an area.
- **Button:** the split button is always there (the user's request). Without room it is greyed out, and its tooltip says why: the memo is too narrow, or the window is, if even maximising would not help.
- **Composer:** a split card always has it below the text, since it would otherwise cover both areas.
- **Opening:** the split button in the header, which starts both areas where the user was reading, or the button on a chapter in the contents, which opens that chapter in the right area and leaves the left one where it is (the user chose both).
- **Strip** (`data-strip`, the user's choice among mockups): on top of each area, with the chapter it is in, the contents of that area and a button to close it. A green line marks the area used last: the arrow keys, the title and links from elsewhere go there, and it has the pill with the last input. The split button in the header closes the other one.
- **Divider:** dragging it, or the arrow keys, changes the widths, down to 320 px; a double-click makes them equal.
- **Both areas are of one memo:** they share the composer, collapsed chapters, sorted tables, highlights and the choice of columns. A link to a chapter of the memo scrolls the area it is in.
- **Kept:** the browser keeps which memos are split, and the share of the left area (`split:` in `localStorage`). While a memo is too narrow, by resizing or shrinking it, it shows one area; the split comes back once there is room.
- **How:** the left area is the memo itself. The right one (`data-area`) is an element in the memo with a copy of its text and buttons, without `data-live` and with other IDs; after an update that replaced the text, it gets a new copy. The layout code in `live.ts`, `place.ts` and `chapter.ts` takes either of them (`paneOf` and `panesOf` in `area.ts`), so the attributes for columns and contents are on each. `input.css` places the parts in a grid.
- Agent memos can't be split. While a user memo is edited, its editor has the whole width.

Two round buttons (`data-to-ends`) at the bottom right of the text scroll it: "To bottom" to its end, the inputs and links below the text included, and right of it "Back to top". The one to the top shows once the text is scrolled down by half of what is in view, but at most 200 pixels; the one to the bottom while the end is out of view, if the text is too long by more than the 44 pixels that the band below takes. Each keeps its place when the other is not shown, so that none moves under the pointer. In flowing columns they also go to the last and the first column, and their arrows point sideways when that is the only way to go. They stand beside the text where there is room (beside flowing columns one above the other if need be), else in a band across the bottom of the text (`data-band`). The band has no background, so the text shows around the buttons and can be selected there (the user's decision); only they themselves cover it. The text then scrolls further by the height of the band (`--ends-cover`), so that its end can be read. They are always above the composer, and show when the composer does: in a card only while hovered or focused last, in a maximised memo always. Agent memos have them too when maximised. `live.ts` places them. An update that replaces the text would stop the gliding, which is likely just after sending an input, so the rest is then scrolled at once. It is scrolling like any other, so the trail and the history stay as they are.

Left of these two buttons, a pill previews the last input written on the memo, on one line: its text on amber and, once an agent is done with it, the reply on green, as in the input's box (the user's choice among mockups). Until then it says "working" on green, or nothing if no agent has it; "no change" and "stopped" are on grey. Inputs that started the memo but were written elsewhere don't count. Quotes are left out of the text; the answers between them, and several notes of a reply, are joined with "·" (`web/lastinput.go`). The pill shows together with "To bottom" and goes once the input is in view above it with the reply, or if it is too high for that, once it starts in the upper half. A click scrolls to the box. Input and reply share the width, and a short one leaves the rest to the other. The pill needs the band also where the buttons stand beside the text; the band then reaches only from the start of the text to the buttons. In flowing columns, the columns of a memo with a pill are shorter by the height of the band, which lies below them.

A click on the text of a memo's title does the same as "Back to top", also when that button doesn't show because the text is scrolled only a little. Next to the text, a click on the header does nothing. Dragging the memo by its title doesn't scroll it, nor does a click while an enlarged image or table covers the text.

What the user is reading in a memo stays in place when something moves the text (`place.ts`): an update that changes the text or the questions above it, a diagram drawn or an image loaded, a new layout of columns and tables, a composer that grows, a change of the window. Whenever the text is scrolled, the first text in view is noted, down to the character. `live.ts` puts it back to the same height after each new layout, or in flowing columns brings the column that it is in now to the front. The place is not noted again until the user scrolls, so columns that get lower and then higher again end where they began. An update replaces the text as a whole, so the noted text is looked up in the new one: by the blocks that are the same, or if it was edited itself, by what is left of it, or else by the nearest block that is still there. A memo at its start stays there. The browser's scroll anchoring is not enough: it loses its anchor when the text is replaced, and does not work sideways. Mermaid draws its diagrams in a hidden element out of the page's flow, as they would otherwise give the window a scrollbar for a moment, which makes a maximised memo narrower.

While a memo's text is in a single column, code blocks, images, diagrams and tables may be wider than it, in a card and maximised. Each starts at the left of the text, also in a list or a quote, and grows to the right edge of the memo but for a margin of 1rem. One that does not fit there is in the middle of the memo instead, and grows on both sides, up to the whole width (the user's decision). Code and tables that are still wider scroll sideways themselves; images are scaled down. In several columns nothing is wider than its column. `input.css` does this (`--inset`, `--view-w`); `wide.ts` measures how far a part is indented and how wide a scrollbar is. That width is left out also while no scrollbar shows, so that the two cannot bring each other back in turn.

A table at the top level of the text that would like to be wider than it (`table.ts`) stands in a box, as wide as it would be without wrapping. In a maximised memo, a ruler at the box's right edge changes that between the width of the text and that of the memo, by dragging or with the arrow keys; a double click resets it. The box grows twice as much as the pointer moves, so that the ruler is under the pointer once the box is in the middle; before that it runs ahead. The ruler's handle stays in view along a high table. A table still wider than its box scrolls sideways in it, with a scrollbar that stays at the bottom of the memo. The width is kept in `localStorage`, by the memo and the table's head, for the 100 tables resized last, over all ideas. A maximised memo with a table that cannot be made as narrow as the text has one column by default; with columns turned on, its tables stay within their column and scroll there.

While a table in a memo's text is hovered, a button above its right corner, or in the corner of its visible part if there is no room above, enlarges it like an image: a copy of it covers the card below the header (`data-zoom`) until the x, a click beside the table or Escape closes it. It scrolls both ways if it needs to, and its text can be selected.

In several columns, a heading stays with the element after it (the user's decision): `keep.ts` puts both in a box (`data-keep`) with `break-inside: avoid`, as Firefox ignores `break-after: avoid`. Headings that follow each other share a box, and a line of at most 100 characters that is bold as a whole, like **Before**, counts as a heading. Only the top level of the text has boxes, not the questions. They are always there, also in a single column, where they change nothing, so no element moves when the number of columns changes. `fold.ts`, `chapter.ts` and `table.ts` go through the text with the functions of `keep.ts`, which look into the boxes. A box higher than a column starts a new one and breaks there after all. Pictures and tables cannot break, so where the columns scroll sideways they are at most as high as a column, and in a box 10rem less, for the headings; a higher table scrolls on its own.

A click on a column's header in a table (`sort.ts`), or Enter or Space on it, sorts the table by that column: ascending, descending, and then in the order of the text again. A column without a header text can't be sorted. A column of numbers with the same unit is sorted by value, dates by day, all else as text; empty cells and dashes come last in both directions, and equal values keep their order. The order lasts until the page is left. It is applied to a fetched page before it is compared, an enlarged table shares it, and a copied memo has its tables in the order of the text.

Dragging an empty part of the canvas pans it, as far as it scrolls.

**The wallpaper:** the user can upload images in the settings ("Wallpaper") and show one of them instead of the canvas's dots. It is the same for all ideas and fills the window (the user's decision). It is kept in the ideas directory, not in the browser, so every browser shows it and a page has it from the start.

- `#wallpaper` lies behind the session bar and the canvas, not on the canvas: it neither scrolls nor zooms. It is `data-live`, and `input.css` goes by its `data-on` for what changes on the canvas: no dots, and links that are darker with a light edge (`data-edge`, a second path below each), or the reverse in dark mode, so that they show on any image.
- "Scaling" is "Fill" (it covers the window, and what sticks out is cut off) or "Repeat" (at its own size, over and over, for patterns). Each image keeps its own, so switching between a photo and a pattern needs one click. The user wanted no other scaling. The preview draws a window five times its size, so that a pattern is in scale.
- "Brightness" is one slider from -80 to 80% with the default in the middle (the user's decision). It puts black or white over the image; white, unlike a filter that multiplies, also brightens dark images. Dark mode puts 35% black over that. The file used to have `dim` (how much black) instead, which is still read. The settings have a small preview, as most of the window may be covered.
- "Fox" comes with the app (the user's choice among nine animals): `store/wallpapers/fox.svg`, compiled into the binary. It is an SVG, as it is made of triangles: 19 KB instead of 290 KB as a PNG, and sharp at any size. The gradient and the shapes under the triangles keep light hairlines from showing between them at small sizes. It can't be deleted and always fills the window, so the settings show neither "Scaling" nor "Delete" for it. A new installation still starts with the dots. `wallpapers.json` holds only its name, `fox.svg`, if it is the one shown.
- PNG, JPEG or WebP, up to 10 MB (`store.MaxWallpaperSize`), more than an image in a memo may have. GIFs are refused, as they can move, and uploaded SVGs, as they can hold scripts. The app goes by the content, not by the name, so an image without an extension is fine. An uploaded image is shown at once. Deleting the one shown brings back the dots.

The canvas zooms from 25% to 200%, with the buttons next to "Reset layout" or with Ctrl and the wheel (or a pinch on a touchpad) around the pointer; "Reset zoom" goes back to 100%. These two buttons show only an icon; hovering shows what they do. Only the canvas zooms, with the CSS property `zoom`, not the bars. Stored positions do not depend on it. The level is a matter of the browser: `live.ts` keeps it in `localStorage` for each idea.

A link's curve is computed in two places: in `view.go` for the page and in `live.ts` while a memo is dragged or resized. Change both together. (`pathTo` in `live.ts`, for a link being dragged out to the pointer, follows the same rules.)

### Unread memos

A memo that an agent created, or whose title or text it changed, has a violet border and says "new 2 h ago" or "updated 3 min ago" in a pill next to the status, on the line below the header, until the user has seen it. A new memo shows when it was created, also if an agent changed it since. Seeing means clicking: anywhere on the memo, also on a button or link in it. Dragging or resizing is no click, and a memo that is merely visible or maximised stays unread. Links, the user's inputs and updates that change nothing do not mark a memo.

- The marks are stored per idea in `unread.json`, apart from the memos, because seeing a memo must not change its version. Memos from before there was this file count as seen.
- A mark holds the memo's version after the change. The page sends the version it shows with the click, so a change that was not on the page yet stays unread.
- `live.ts` removes the mark at once and leaves the memo exactly as the server will send it. Otherwise the refresh that follows would replace its header and undo what the click did there, such as selecting a word.

### Memo activity

Every change an agent makes to a memo is recorded, so that the user can see what happened lately and who did it.

- `app` appends a `store.Activity` to the idea's `activity.jsonl` where it marks a memo unread: when an agent creates a memo, when it changes a memo's title, text, status or questions (when `ContentVersion` moves; not for links or updates that change nothing), and when the control agent archives one (`archive_memos`). Each holds the time, memo, version after the change, kind (`created`, `updated`, `archived`), the agent's ID and role, and the memo's status after the change and whether it has questions for the user then, and a subagent's task and runner (from when they were recorded), as its own record goes when it is pruned or the agents are reset. The user's own archiving is not recorded. A failure to append is only logged, like a failure to mark a memo unread.
- The log is one JSON object per line and only grows; a line cut short by a crash is skipped, as in transcripts. A reset of the agents keeps it. There is no migration: an idea from before has an empty log, and nothing is reconstructed.
- **Reads** (`app/read.go`, `store/read.go`): `get_memo` goes through `App.OpenMemo`, which records which agent or helper opened which memo and when it first did, in the idea's `reads.jsonl`. It is the same for every kind of agent. A failed call records nothing, and neither do the app's own lookups (`GetMemo`). They are not in the activity log, whose entries the updates sidebar shows. A new read is published to those who watch the agent's transcript, not to the whole page. Like the log, the file only grows. Migration 3, "reads from transcripts" (`store/migrate_reads.go`), fills it for older folders: up adds the `get_memo` calls in the transcripts of the agents and helpers there are, with their times and without those that failed. Down does nothing, as an older build goes by the transcripts and ignores the file; going up again adds what was read meanwhile. An agent's list does not include what its helpers read; they have lists of their own.
- **Updates sidebar** (`web/templates/updates.html`): the Updates button in the first group of the session bar (`#updates-toggle`) shows or hides it. Whether it is open is kept in `localStorage` for each idea, as the zoom is. It is a floating panel beside the session bar, 400 pixels wide (the user wanted it wider than the groups of the bar), or less in a narrow window, and lies over the canvas like the settings, so that the memos don't move (the user's decisions). `sidebar.ts` closes it with the button, × or Escape, and when a memo or transcript is maximised, as it would cover a part of it. When a chip shows a memo, it stays open and the memo goes to the middle of what it leaves free; only if the memo would be below it, for example at the left edge of the canvas, it closes. Only its list is `data-live`. It shows the user's inputs with the replies to them, and changes by agents, at most 100 of each, those for which something happened last first. Two checkboxes, "Your inputs" and "Agent changes", choose what it shows: the page has all rows, marked `data-row`, and `input.css` hides those that do not go with the boxes. With both ticked, a change is shown in the reply to its input, and only one that belongs to no input has a row of its own. At first only "Agent changes" is ticked; the user's choice is kept in `localStorage` for each idea (`updates-shown:<path>`). Activities by the same agent (or the same helper of it) on the same memo and for the same inputs that follow each other make one row ("created, updated 3×"), with the latest time and what the agent said about them. Memo statuses are shown on the memos and in the agents' tooltips, not here. The latest row of an unread memo has a violet dot. Chips of archived memos are faded and struck through.
- **Replies to inputs:** each input is shown with what became of it, in its box: at the bottom of its memo and in the updates sidebar (`web/reply.go`).
  - With every change to a memo, an agent names the inputs it is for (`input_ids`) and says in a few words what changed in which chapter (`changes`), or sets `minor`. `checkChange` (`app/progress.go`) refuses the change if a subagent names an input it was not given and that no message waiting for it holds, or none although it was given some, or if a heading is not in the memo after the change. The control agent may name any input of the idea, or none. A note longer than 120 characters is cut rather than refused, as the agent would have to send the memo again. Agent memos need none of this.
  - To check this, each `store.Message` holds the IDs of the inputs it passes on, and an agent's record all it was ever given (`inputs`).
  - The activity stores the inputs, the notes with the chapter's slug, and when the turn began. A later note on the same chapter in the same turn replaces the earlier one. A memo with only minor changes is listed without a note. If the chapter is gone, the link opens the memo. An archiving by the control agent counts as for the input it is working on.
  - `inputs.jsonl` records when an input was sent and when the work on it finished or stopped (the agent was cancelled or failed): once no agent has it in its current message or queue any more (`settleLocked`). An input that was finished stays so when it is passed on again as background. Inputs from before have no record, and so no reply until a change names them.
  - The blue dot on an agent means that it has the input and is not done with it. That follows from the agents' records and is not stored. The control agent is left out once a subagent has the input. An old input passed on as background gets no dot and keeps its reply (`replies.background`): the work on it was recorded as finished, or it is from before that was recorded. One that the control agent finished without any change to a memo counts as new work when a subagent gets it, as the control agent may pass it on late, for example when too many agents were running.
  - A memo that an agent is at work on has a green pill "working" with a pulsing dot in place of its status, which it names when hovered, and a blue border. The unread mark has no dot, so that a dot always means work. This follows the inputs too (`setWorking`): it shows while a running agent, the control agent included, has an input written on that memo and is not done with it, background aside. So it shows as soon as the user sends the input. A memo that the control agent named as the place of the result (`result_in`) shows it too. An agent that has no such memo, but for example one on the idea or only a note, marks the memo it was started for (`memo_id`), if there is one. If the control agent passes an input on only in its own words, the app cannot follow it.
- **The input that started a memo:** the first entry in the list of inputs at the bottom of a memo is the input that made an agent create it, or all of them if the agent named several, with where it was written: a memo's chip or "on the idea" (`setStarters` in `web/reply.go`). It comes from the inputs of the memo's `created` activity; nothing else is stored, so memos from before activities had inputs, and agent memos, show none. The reply is not repeated there. A long input is cut to four lines with a "Show all" button. Whether the button is needed depends on the width, so `web/starter.ts` measures it in the browser; it also keeps which ones are open, until the page is left, and marks them in a fetched page as `fold.ts` does.
- **Many inputs on a memo:** a memo with more than four inputs, counting those that started it, shows the last three at first, and "Show all (5 earlier)" above them shows the rest (`hideEarlier` in `web/reply.go`). An earlier input that an agent is working on is shown too. The server marks the hidden ones; `live.ts` sets `data-all-inputs` on the memo's card, so the choice survives updates until the page is left.
- **Archive sidebar** (`web/templates/archive.html`): the Archive button next to Updates (`#archive-toggle`) shows or hides it. The Updates, Archive and Settings buttons are joined into one control, like the send button and its menu, with the button of what is open in green. Settings has a gear without a label (the user's decision). It takes the same place as the updates sidebar, and at most one of the two is open: opening one hides the other. The settings are no sidebar: they lie over it and more of the canvas (see Settings UI). Which one is open is kept in `localStorage` for each idea (`sidebar:<path>`, holding `updates`, `archive` or nothing; the older `updates:<path>` key is read once and dropped). Only its list is `data-live`. It lists the archived memos, the latest archived first, each with its title, the start of its text as plain text (clamped to two lines), when and by whom it was archived ("you", "the control agent", or "a former control agent" whose record went with a reset), and an Unarchive button. The button is marked `data-unarchive` like the link chips of archived memos and does the same: no confirmation, and the canvas shows the memo once the update has drawn it, while the sidebar stays open if it doesn't cover the memo. A user memo has its pill "only you" there too.
- A row's memo chip shows the memo (see below); its agent chip opens the agent's tooltip, pinned, next to the session bar, or to the sidebar that the chip is in. If a helper made the change, the chip names the helper and its agent, and opens the helper's transcript there. An agent whose record is gone (pruned, or by a reset) has a dashed chip that does nothing, with the task and runner that the activity recorded, or "Former agent" for older activities. The same chip (`agent-chip`) stands under the replies in memos, where it stays once the agent is done.
- **Agent tooltip:** its head lists, folded into one line ("Memos: changed 2 · read 3"), the memos the agent changed (from the log, one row per memo) and those it read but did not change, the latest first. Read means that it opened the memo with `get_memo` (see Reads); lists from `get_idea` and `search_memos` do not count, or every agent would have read every memo. The memo the agent was spawned for is named in the head already and not listed again as read. The transcript stream sends the head again when there are new reads. `live.ts` keeps the list open or closed when the head is replaced.
- **Memo chips:** every link to a memo is the same chip, drawn by `memoChip` (`web/memoref.go`): the start of the memo's title, and on hover all of it and the memo's ID. Memo IDs in texts (memos, inputs, transcripts) and links to them, `[text](#id)`, become chips, and the templates call `memoChip` for the links at the bottom of a memo, the rows of the updates sidebar, and in an agent's tooltip the memo it concerns, its notes and the memos it changed or read. The chip of an archived memo opens the archive sidebar at that memo; only at the bottom of a memo does it restore the memo instead.
- **Chapter links:** a link to a heading of the same memo, `[Name](#name)`, with slugs as on GitHub (`internal/chapter`), also from its questions. `chapter.go` marks headings (`data-chapter`) and links (`data-to-chapter`); they are no `id`s, as several memos may have the same heading. The link is a chip like those of memos, `› Heading`, whatever text the agent gave it. While a link is hovered or focused, `chapter.ts` puts a border around the chapter and its entry in the contents, without scrolling. The border is a box for each column the chapter is in, measured from the text and laid over it, so it moves nothing; like the folds, it is given to a fetched page before it is compared. If the chapter is in columns out of view, the triangle on that side of the text turns green. A click scrolls there as the contents do, and expands the chapter if it is collapsed. A link to no heading is shown as plain text, and the memo tools return a `warning` to the agent that saved it.
- **The trail** (`trail.ts`, `#trail` in the session bar): the memos and chapters that the user followed links through, the app's chip for each memo, with the chips of its chapters below it, and a line that links the chips (the user's choice among mockups). The one the user is at is green, and those after it are outlines. The group is about four chips high at most, then it scrolls and keeps the current one in view. A click on one goes back to it, scrolled as it was left. Each memo is an entry in the browser's history, so Back goes from memo to memo; jumps within a memo only replace the address (`#memo/chapter`). The entry holds a number; what belongs to it is in `sessionStorage`, for each idea. Going back keeps the later places until another link is followed. The trail ends when the user clicks in another memo, shrinks a maximised one, or the memo is archived; Back to an entry shows its trail again. A link outside the memos starts a new one. The group only shows while there is a trail, and not in windows lower than 680 pixels. A checkbox in the settings hides it, for all ideas in this browser (`localStorage`); the history works without it.
- **Links to chapters of other memos:** `[Name](#id/name)` is a memo chip with the heading, `Title › Heading`, wherever memo IDs become chips. The server looks for the headings of a memo when a link first asks for them (`memoChapters`). If the heading is gone, it is the chip of the memo. A click shows the memo as its chip does and then goes to the chapter; an agent memo is maximised for it, as its card has no text. A page opened with `#id/name` goes there too.
- **Showing a memo:** a memo chip (`data-jump`) scrolls the canvas until the memo is in the middle of the view, or its top if it is higher, brings it to the front and lets it flash (`data-flash`, an outline, as box shadows are taken by the ring). While a memo is maximised, the chip maximises the memo it links to in its place instead. It does not zoom and does not mark the memo as seen: that still takes a click on the memo. A click with a modifier key is left to the browser, which follows the `#id` link.

### Content

Memo content and inputs are Markdown. `web` renders them with `goldmark` (GitHub flavoured) and sanitizes the HTML with `bluemonday` (UGC policy, plus the `language-…` class of code blocks) before marking it `template.HTML`. An idea's title is the first line of text of its first input, without the markup, or "Image" if there is only an image, until the user renames the idea in the settings (`App.RenameIdea`, `POST /ideas/{id}/settings/title`). A name is plain text on one line, at most 80 characters, and not empty. The session bar shows it, and the settings of every idea list it, so renaming notifies the pages of all ideas. The control agent is not told; `get_idea` returns the current title.

### Images

Images are PNG, JPEG, GIF or WebP, at most 5 MB each. A message may have 10 images and other files together. Markdown refers to them as `![alt](/ideas/<idea-id>/images/<name>)`. The same reference works in inputs, memos and prompts to agents.

- Images are sent with the message, not before. A message is a multipart form. Each image is a file in it, whose field name is `attachment:` and 32 random hex digits; the Markdown in the field `text` refers to the image by that name. The app stores the images and replaces exactly these names by the URLs. As they are random, nothing that the user types is taken for one.
- `store` goes by the content to tell the type, not by what the browser says. `app` checks all images before it stores anything, so a message with a bad one is refused as a whole.
- `web` refuses requests of more than 205 MB and files that the text does not refer to. The templates pass the limits on to `composer.ts`, so they are defined only in Go.
- Only names of the form that `AddImage` makes are accepted, so a name cannot lead out of the images folder. Images are served with their type and `X-Content-Type-Options: nosniff`.
- Agents see an image by calling `get_image`, which returns it as MCP image content. A subagent needs the reference in its prompt; the system prompts say so.
- Subagents add images of their own (screenshots, mockups) with `add_image`, which uploads like `add_file` (see Files). The image goes through the same checks as an upload in the browser.
- Images are never deleted.

### Files

The user sends files of any type, at most 20 MB, with a message, and subagents attach them and link them in memos, both as `[test.log](/ideas/<idea-id>/files/<file-id>-<name>)`. For agents, the contents move with `curl` between the app and the machine the agent runs on, so they never pass through an agent's context unless it reads them. The code is in `app/files.go` and `mcpserver/files.go`.

- **From the user** (`composer.ts`, `web/message.go`): files are picked with the paperclip, pasted, or dropped anywhere on a memo, and stand as chips in the draft. They are sent like images (see Images), in form fields named `file:` and 32 random hex digits, with their names. Images that are not PNG, JPEG, GIF or WebP go this way too.
- **Deleting** (`App.DeleteFile`): the list of files at the bottom of a memo has a button for each that deletes the file from the disk, whoever attached it. No memo is changed: links to the file show as plain text. The names stay in the idea's `deleted_files` until the control agent is told with its next prompt, with the memos that link to them. Files are served with `no-store`, so that the browser keeps no copy.
- **Upload:** `add_file` (or `add_image`) takes a path and returns a `curl` command. The agent runs it with Bash, and it prints the Markdown reference. The reference comes from the upload, not from the tool, so that no memo links to a file that never arrived.
- **Download:** `get_file` takes the name from a link and returns the size and a `curl` command, which saves the file in the agent's temp dir and prints its path.
- **A memo's text** (`app/memofile.go`) moves the same way, so that agents need not type a long one. `create_memo` and `update_memo` of subagents and CLI sessions take `content_file` instead of `content` and return a `curl` command; the memo is created or changed when the file arrives, and the command prints its ID and version. What can be checked without the text is checked in the tool call. The file must be UTF-8 text of at most 1 MB. `get_file` with `memo_id` gives the text as a file, as it was at the call, with the version in the result and in the file's name. `update_memo` with `content_file` compares its `version` with the memo's `content_version`, in the call and again in the same step that stores the text: inputs and links added since do no harm, any other change refuses it, and the agent still has its file.
- **The app makes the whole command.** It never opens the agent's path, so this works on every runner, with the agent's own rights. The path is quoted for the shell. File names keep only ASCII letters, digits, `.`, `-` and `_`, as one agent chooses them and another runs a command with them. `--noproxy '*'` keeps `curl` from using a proxy.
- **URL:** the agent's own MCP URL (`App.agentMCPURL`: `127.0.0.1` on an ssh runner) plus `/files/<code>`. It is right wherever the agent's tools work, and lies below `/mcp`, so a port that serves only `/mcp` is enough for agents.
- **The code** is random, kept in memory, and good for one file in one direction, once, within 10 minutes. It stands in for the bearer token, which stays out of commands and transcripts. A transfer that fails, for example a refused image, can be tried again with the same command.
- **Subagents only,** and they need Bash: without it, the tools say so instead of returning a command.
- **In the browser** (`web/file.go`), plain text is shown, going by the content; everything else is sent as a download, so that HTML or SVG cannot run scripts with the app's origin. `nosniff` and a `sandbox` policy back that up.
- **Links to source code** (`web/sourcelink.go`): a link to an absolute path, `[shop/app/title.go:12:6](/home/me/shop/app/title.go:12:6)`, opens the file at that line and column where `fileLinkTransform` in `runners.json` says, by default in the Zed editor (`zed://file{path}`). The memo keeps the path; only the page has the URL, so texts don't depend on the editor. Paths of the app itself (`/ideas/…`, `/static/…`, `/mcp…`) and paths outside of links stay as they are. A path may be percent-encoded or not, so a file whose name has something like `%20` in it needs `%2520`. The server marks these links with their path (`data-file-path`), sanitizes the text, and only then puts the URL in (`openFileLinks`): the sanitizer can't know the user's URLs, and a text only controls the path in them. Quoting or pasting such a link (`keepFilePath` in `composer.ts`) turns it back into the path. The browser hands the URL to a program on the machine it runs on.
- **Links to files on a runner** (`web/filelink.ts`): agents on every runner link to files by the path they have there, and the app doesn't track where a path is from. If the idea allows an `ssh` runner with a `fileLinkTransform` of its own, a menu below a hovered or focused link in a memo offers this machine and those runners (`#file-places`). A choice opens the file and is kept for all links in the memo, in the browser; before one, they open on this machine. Links that open on a runner show its name in its colour. Outside of memos (transcripts, settings, the sidebars) links always open on this machine.
- **Links with a scheme** are never transformed. The sanitizer lets `http:`, `https:`, `mailto:` and all `zed:` links through, and leaves only the text of others.
- **File chips** (`web/filechip.go`): a link to a file, in memos, inputs and transcripts, is a chip like those of memos, with an icon, the file's name whatever text the link has (or the text, if it is the name before `CleanFileName`), its size, and a button that downloads it. A click on the name opens text in a new tab and downloads other files. Whether a file is text, and its size, are read from the file each time the chip is drawn (`FileInfo`). A link to a file that doesn't exist is shown as plain text. The bottom of a memo lists the files that its text and questions link to, each once, after the linked memos (`renderMemo` collects them); a file that no memo links to is shown nowhere. Quoted or copied, the chip is a plain link again (`plainFileChip` in `copy.ts`).
- Files are never deleted.

### Diagrams

A fenced code block with the language `mermaid` in a memo's content is shown as the diagram it describes. Subagents learn of it from their system prompt. The server only keeps the language on the code block; the browser draws it:

- `diagram.ts` loads Mermaid when the first such block turns up, draws one diagram at a time (Mermaid measures text in the page) and puts it in the code block's place as an `<img data-diagram>` in a `<figure data-diagram-box>` with the SVG as a `data:` URL. As an image it is enlarged by a click like any other, where it fills the space (`data-fill`), and copied with the memo.
- Mermaid writes the SVG as HTML (a line break in a label is an unclosed `<br>`), but an SVG image has to be XML. So `diagram.ts` reads it as HTML, writes it as XML and checks that the result parses.
- Each diagram is drawn twice, with Mermaid's themes `neutral` and `dark`; when the mode changes, `diagram.ts` swaps the images. Copying a memo always takes the light ones.
- Agents are told to set no colours, but to highlight nodes with the classes `good`, `bad`, `new` and `muted`, which `diagram.ts` colours for both modes. They don't apply to a diagram that defines classes itself.
- A diagram that sets colours itself can be hard to read in dark mode. A button that shows while a diagram is hovered, in dark mode only, switches it to its light image on a light panel (`data-light-panel`) and back. The browser keeps the choice by a hash of the diagram's source, so it holds until the diagram changes.
- Drawn diagrams are kept by their source. Before an update compares a fetched memo with the one on the page, the code blocks in it that are drawn already are replaced too, so a memo whose text did not change compares equal and is left alone, and a changed one keeps its diagrams without drawing them again.
- A diagram that Mermaid cannot parse, or whose SVG is not valid XML even so, stays a code block, with the error in the browser console. Mermaid runs with `securityLevel: "strict"`, and an SVG in an `<img>` runs no scripts.
- The server lets browsers keep `static/mermaid/` for good; `diagram.ts` asks for it with its version.

### Copying code

Each code block in a memo's text and in the inputs on a memo has a button in its top right corner that copies its code as plain text, as written. It shows while the block is hovered (always on touch screens), and a check shows for a moment after copying.

- `copy.ts` adds the buttons in the browser, so the sanitizer and the Markdown of memos stay as they are. Like the diagrams and folds, they are added to a fetched page before it is compared, so a memo compares equal, and they are stripped when a memo is copied.
- What is copied is the text of the `<code>`, so highlighting (spans) is left out.
- A code block wider than the memo scrolls sideways on its own; in columns its lines wrap instead. It is the `<code>` that scrolls, not the `<pre>`, so the button, which is placed in the corner of the `<pre>`, stays there. An update of the memo keeps how far its code blocks are scrolled.
- Diagrams get none: they are images by then. One that Mermaid cannot draw stays code and has a button.

A heading in a memo has a button behind its text that copies the URL of its chapter (`…/ideas/<idea>#<memo>/<chapter>`), shown and stripped the same way, also by `copy.ts`. A click on it does not fold the chapter.

### Highlights

The user can highlight text in a memo: selecting some shows *Highlight* next to *Quote* (`selection.ts`), and a click on a highlight, or selecting text inside one, shows *Remove highlight*. There is one colour (the user's decision).

- **Not for agents:** no MCP tool returns highlights and no prompt mentions them. They are stored per idea in `highlights.json`, apart from the memos, so that they do not change a memo's version. This hides them only from the tools: an agent whose sandbox can read the ideas directory or fetch the page could find them.
- **What is stored** (`store.Highlight`): the words, 32 letters of the text before and after them, and where they began. The server never looks for them; it passes them to the page as JSON (`#highlights`), and `marker.ts` finds them in the text shown.
- **Finding them:** spaces do not count, as they depend on the HTML. Where the words occur several times, the text around them decides, then the place where the highlight was made. If that is not clear, or the words were changed, the highlight is not shown, without a notice (the user's decision). It stays in the file, so it is back if the words are.
- **Drawing:** with the CSS Custom Highlight API (`::highlight(user)`), not with elements, so that the text still compares equal in live updates, and quotes and copies have no trace of highlights. A browser without it (Firefox before 140) gets no *Highlight* button.
- **What can be highlighted:** the memo's text with code and tables, also a sorted one, as its rows count in the order of the text. Not the questions, inputs, diagrams and titles in memo chips.
- **Overlaps:** a highlight that overlaps others takes their place, in one request: `POST /ideas/{id}/memos/{memo}/highlights` with `add` (JSON) and any number of `remove` (IDs).
- An archived memo keeps its highlights for when it is restored.

### An empty idea

There is no page to start an idea (the user's decision). "+ New idea" in the settings, and the start page while there are no ideas, open an empty canvas. It has the background of any canvas, the wallpaper or the dots (the user's decision; `.canvas-empty` in `input.css`). A hint in its middle says that a click adds a memo, and that pointing at the left edge, where the bar slides in, leads to the control agent. It is in a box, so that it can be read on a wallpaper, and makes way for the card of *Add Memo*. While the control agent works and there are no memos yet, the box says so instead.

- **Title:** the idea is called "Untitled idea" (`Idea.Untitled`) until its first input, on the idea or for a new memo, gives it its title (`Store.TitleIdea`), or the user names it in the settings.
- **No pile of empty ideas:** ideas can't be deleted, so `App.NewIdea` opens the untitled idea that nothing was done with yet, if there is one, instead of creating another.
- **Runners:** it allows what `new_idea` in `runners.json` says; the settings change that.

### Composers

The places to write a message (the session bar, each memo card and the card of *Add Memo*) are the same Quill editor, made by `composer.ts` from the template `editor`.

- **Formats:** bold, italic, inline code, code blocks, links, bullet and numbered lists with nesting, quotes and images. The editor drops everything else, also from pasted text. The toolbar appears when text is selected.
- **Keys:** in the bar and the cards, Enter sends, Alt+Enter hands over first and then sends, and Shift+Enter makes a new line or list item. Ctrl+Enter (or Cmd+Enter) sends too.
- **Controls:** the runner select (when there is a choice of runners), the paperclip and the send button are part of the field. In the bar they stand below the text (`data-stacked`). In the cards they stand beside it, on one line. Where that is too narrow, the select shrinks first, down to its dot and arrow. Once the text has the focus, until the focus leaves the composer, and while there is a draft, the text gets the full width and they stand below it (`stack` in `composer.ts`); the composer then grows upwards. In the bar, the circles give way to it, up to 40% of the window's height. A press between them goes to the text.
- **Send button:** in the bar and the cards, a button sends too, and the menu next to it offers "Send" and "Hand over first, then send" (`handover=1`). Both are off while there is nothing to send. The menu is a popover that `composer.ts` places.
- **Quick replies:** in a memo's composer, that menu starts with texts to send with one click, so its button also works without a draft. Without a draft, a click sends the reply, with the runner chosen in the composer. With one, it only adds the reply on a new line, and so does Alt+click without one. A reply is an ordinary input of plain text; if sending fails, it becomes the draft. When there is no draft, no entry is chosen as the menu opens, so that pressing Enter twice sends nothing. The bar's composer has none, as the replies are about a memo ("archive this"). They are the same for all ideas: `quick-replies.json` in the ideas directory, a list, edited in the settings one per line (`POST /settings/quick-replies`, `App.SetQuickReplies`). Until they are changed there is one, `store.DefaultQuickReplies`; an empty list stays empty.
- **Size:** an editor grows with its text, up to 160 pixels in a card. The toolbar stays within the view of the canvas, and the cursor within the editor, at any zoom: Quill's own code for that only works at 100%, so `composer.ts` replaces it.
- **Markdown:** `markdown.ts` converts the editor's document so that the server's renderer shows what was in the editor. It escapes typed text that would otherwise be Markdown. `markdown_test.go` has typical results.
- **Images:** can be pasted, dropped or picked. The browser shrinks them to 1568 pixels on the longer edge, as Claude sees nothing more in larger ones. GIFs stay as they are, because they may be animated.
- **Sending:** goes through `fetch`, without loading the page again, so the canvas, a maximised memo and other drafts stay as they are. If it fails, the draft stays and the reason is shown below it.

### User memos

The user writes memos of their own with *Add Note to self*, below *Add Memo* in a menu that opens where they click the background (the user's decision). The memo's corner goes there, or to the nearest free place. After dropping a link there, the new memo is linked (`link_to` in the form). The menu doesn't open while something else is open or being written. Agents neither see them nor are told of them. The code is in `store/usermemo.go`, `app/usermemo.go`, `web/usermemo.go`, `web/usermemo.ts` and `web/rawmarkdown.ts`.

- **Not for agents:** a user memo is a type of its own (`store.UserMemo`) in a folder of its own. `store.Memos` and `store.Memo`, which everything for agents reads, don't have them, so new code can't hand one to an agent by forgetting a check. Only the web UI and the layout use `CanvasMemos`, which has both sorts (`Memo.User`). To an agent, the ID of a user memo is that of no memo. `mcpserver/usermemo_test.go` and `app/usermemo_test.go` check the tools and the control agent's prompt. As with highlights, this doesn't stop an agent whose sandbox can read the ideas directory.
- **Links** are stored on the user memo only, also those to an agent's memo, whose version and updated time don't change. Linking, archiving and restoring go through the same requests as for other memos, but nothing is noted for the control agent. Nor is a deleted file that only user memos link to (`onlyInUserMemos`).
- **Card:** a blue header and the grey pill "only you" in place of a status, which says on hover that agents don't see or edit it, as the button for a new one does. It has no message field but a bar with *View* and *Edit*. Bookmark, "have a look", highlights, sizes, places and maximising work as on other memos. A new one is placed in the middle of the view, or at the nearest free place (`layout.PlaceNear`); nothing else moves.
- **Editor:** Quill without headings, tables, code blocks, lines and the like, or a field with the Markdown for texts that have these. What fits is not a list of features: a text fits if the page shows the same after it went into Quill and back through `toMarkdown` (`fit`, with `POST /ideas/{id}/preview`). So no text is changed by opening it. When the user types or pastes Markdown that Quill can't show, such as `## `, the field takes over at once, with the cursor in the same place (`rawmarkdown.ts`). Ctrl+Z right after that keeps the characters as plain text. The *Markdown* button changes between the two, and is off while only Markdown can show the text.
- **Images and files** are uploaded when they are added (`POST /ideas/{id}/uploads`), not with the text. They are ordinary images and files of the idea.
- **Saving:** 0.8 seconds after the last change, and when the memo is closed or the page is left. A save names the version it is based on; if the memo was changed in another tab, nothing is overwritten, and the bar offers to save over it or to load the other text. While the memo is edited, the card has `data-editing`, which live updates leave alone, as they do the editor.

### Agent memos and handovers

Agent memos are the agents' working notes: memos with a `kind`, `handover` or `notes`, that the user need not review. Anything the user should read, decide or answer goes into a normal memo.

- **Data:** `store.Memo.Kind` (empty for a normal memo). `store.AgentRecord.AgentMemos` lists the agent memos an agent works with, its handover memo first; several records may list one memo, and who uses a memo comes only from these lists (there is no owner on the memo). `AgentRecord.Handovers` counts a subagent's handovers, `FirstPrompt` keeps its task for a fresh session. `Idea.ControlHandover` is the ID of the control agents' handover memo, since control agents change ID at each handover.
- **Rules:** agent memos take no status, questions or inputs (`checkReport`, `App.Input`). Changes to them mark nothing unread, record no activity and are not reported to the control agent. Any agent may edit them; the prompt says to edit only one's own agent memos, and in a handover memo only the shared part and one's own `## State: <agent>` section. Subagents create `notes` memos with `create_memo(kind: "notes")` (added to their `AgentMemos`), and may `link_memos` an agent memo they work with. Only the app creates `handover` memos. `get_idea` lists agent memos apart, with the agents using them.
- **Subagent handover:** a message with `Handover` set. Flow 1, the button with the handover icon in the agent's tooltip (`App.HandOver`), queues it after the current turn; the new session waits for the next message. Flow 2, `send_to_agent(handover: true)`, queues it with the request in `HandoverFor`, followed by the request itself, so the new session starts at once. The handover turn: the app creates the handover memo if the agent has none (or it was archived), titled after the task memo (stored without a prefix: wherever a handover memo's title is shown, to the user or to agents, the app puts "Handover: " in front, from its kind), linked to the task memo, from a template (Goal, Decisions and why, Dead ends, Open questions, Key files and commits, then a State section per agent); it notes the memo's version and sends the handover prompt. After the turn, if the memo is unchanged, the answer goes into the agent's State section. Then `SessionID` is cleared, `Handovers` raised, and the transcript gets a `session` divider. The control agent is not told. The first prompt of the fresh session: its task (`FirstPrompt`), the handover memo inline with the name of its State section, a list of its `notes` memos, then the message.
- **Shared handovers:** `spawn_agent(from_handover, agent_memos)` puts the memos into the new agent's `AgentMemos`, adds its State section to the handover memo, links that to its task memo, and starts its first session with the memo, as above.
- **Control agent:** see Rotation. "Hand over first" in the idea's composer posts `handover=1`, and `App.InputAfterHandover` queues a handover for the input before the input itself, which goes to the successor. In a memo's composer, "Hand over first" doesn't rotate the control agent: the input reaches it with a note to pass it on with `send_to_agent(handover: true)`, which a new agent doesn't need.
- **Warm handover:** after each control agent turn the app (re)starts a timer per idea (`Options.AfterFunc`, so tests use a fake clock). When it fires and the control agent is still current, idle, with nothing queued and at least `-warm-handover-min` tokens of context, it queues a handover. Reasoning: resuming after the cache expired (about an hour idle) rewrites the whole context at cache-write price; a successor starts with only the memo.
- **Web:** an agent memo is a compact, blue-tinted card with only its header (the title, below it version and age, or "<agent> is editing" during a handover turn; copy, archive and maximise on hover), `layout.AgentCardHeight` high. Maximised, it shows its content and who uses it, without a composer. Links to and from agent memos are blue. The agent tooltip has "Hand over", a Sessions count, and a Notes line with the agent memos (Open maximises one, Copy ID).
- **Layout:** `layout.PlaceAgentMemo` puts an agent card under the first linked memo that has a place, below the cards of its group there, in steps of the card's height; `Rings` leaves agent memos out of the rings and then places them the same way, within the group they belong to.

### Messages and concurrency

- Each agent has a mailbox: the queue in its record and, while there is something in it, a goroutine that handles one message at a time (`agents.New` for the first, `Send` after).
- `spawn_agent` and `send_to_agent` return at once with the agent ID. When the subagent's turn ends, its answer is queued to the control agent's mailbox as a message.
- The control agent is created on the idea's first input. Its answers are text (no schema); they are stored as the record's `Result` and shown in the UI, nothing else.
- Messages to the control agent are plain text with a header, for example `[input 3f9a0c12 on memo m1 "What does a house need?", about "Balcony"]`, where `3f9a0c12` is the input's ID or `[result from agent a3, task "…"]`.
- A control agent's prompt may end with notes from the app: the suspended subagents, when that list has changed (see Stopping and restarting), and the memos the user archived or restored since a control agent was last told (see Archived memos).
- After an exchange, `Context` is the context size of the turn's last API call: `input_tokens + cache_creation_input_tokens + cache_read_input_tokens` from the result's `usage.iterations` (the top-level `usage` sums every API call of the turn, so it overstates the context when tools were used). `Tokens` adds up all exchanges.
- Rotation: when the control agent's `Context` reaches `-rotate-at`, the app queues a handover message (`Handover` and `FinishWork` set) at the front of its queue. The handover prompt names the control handover memo, which the app creates if needed. When the agent calls `finish_work(summary)`, or ends the turn without it, its record is marked finished; if it did not change the memo, the summary (or its answer) goes into the memo's `## State: control agent` section. The next message starts a new control agent with the continue prompt, which holds the memo's content.
- **Messages during a turn** (`app/midturn.go`, `agents/input.go`): a subagent that is working gets the control agent's messages at once, headed `[message from the control agent]`. `agents.Config.OnInput` keeps `claude`'s stdin open for that; control agents don't have it.
  - A message stays in the record's `queue` until `claude` reports that it has read it (`EventRead`); then it moves to `read`, which is cleared when the turn ends. So one that was not read starts the next turn, and after a stop or crash the read ones are given again together with `current`.
  - Handovers have turns of their own. Messages queued after one wait for it, and a handover turn takes no messages.
  - If a message is unread after 5 s and a command is running, the app moves the command to the background and tells the agent so. The command is not stopped.
  - `send_to_agent(stop_running: true)` interrupts the agent and stops its background commands before the message. The control agent may do that only when the user asked for it. It is refused while a handover is queued or running.
  - The turn ends when `claude` has answered, no message is unread and no background command or helper is left. There is no time limit while one runs: when it ends, `claude` goes on in the same turn, and with stdin closed no message could reach it there. So an agent stays `running` as long as they do; `claude` stops commands after at most 2 hours, for helpers no limit is known.
  - `App.Send` returns what became of the message (`Delivery`), and `send_to_agent` says so: passed on, or queued because the turn is only starting, for a handover, or because the turn takes no more messages. `list_agents` counts the messages an agent has not read (`unread_messages`).
  - `claude` may answer several times in a turn; the texts are joined into one report.
- An agent is `running` from the moment a message is queued for it until its mailbox is empty. Only running agents can be cancelled (`AgentRecord.Cancellable`).
- Cancel: cancels the context of the agent's running call (SIGINT) and drops its queued messages; status `cancelled`.
- A subagent's built-in tools are stored in its record (`tools`) when it is spawned, so it has the same ones after a restart. On start, stored tools that a subagent may not get are dropped and logged, so an edited record grants no more than `spawn_agent` does. Records from before tools were stored have no `tools` field, unlike those of agents spawned without tools, which have an empty list. Such agents are still shown, but `send_to_agent` refuses to continue them and tells the control agent to spawn a new one: running them without tools would only fail later and look like a setting, and their tools cannot be guessed.
- **Model:** `spawn_agent(model)` takes one of `app.SubagentModels`: `opus`, `sonnet` or `haiku`. They are claude's aliases, passed on as `--model`, so each stands for the latest version that the claude on the agent's runner knows, and the app needs no list of versions. The choice is stored in the record (`model`), so the agent keeps it after a restart or a handover. Without one, `-model` applies (default `app.DefaultModel`, `opus`), also to agents started before; the control agent always uses that. The default is not stored: `App.Agents` fills in `Model` for every agent, for `list_agents` and the tooltip. The model that really answers comes from claude's stream: each `message_start` names it (`EventModel`), which costs no extra prompt. The record keeps the latest as `used_model` (for example `claude-opus-5-6`); `list_agents` gives both, and the tooltip shows it instead of the alias once there is one. The app always passes `--model`, so the model in claude's own settings does not apply.
- **Effort:** how thoroughly an agent thinks, one of `agents.EffortLevels`, passed on as `--effort` with every turn. An agent runs at the first of these that is set: its own level (`effort` in the record; subagents only), the idea's level for its role (`Idea.Effort`, *Settings*), `-effort` (default `app.DefaultEffort`, `medium`). The own level comes from `effort` on `spawn_agent` or `send_to_agent`, or from the menu in the tooltip (`App.SetAgentEffort`); in a control agent's tooltip, that menu sets the idea's level. The control agent may only set it if the user or the idea's instructions ask for it. A change applies from the next turn: `useEffortLocked` opens the session again with the new level, which keeps the prompt cache (checked with 2.1.355). So a message that a working agent reads during its turn is still answered at the old level. `list_agents` shows the level that counts, but no tool description names the idea's level: that would change the control agent's tools, and it would hand over. Helpers on their agent's model run at its level, those on another model at that model's default.

### CLI sessions

The user can connect the Claude sessions they start themselves. The app shows that they exist and which memos they touch, and gives them access to the memos. It does not run them, has no transcript of them and cannot send them anything. The code is in `app/cli.go`, `mcpserver/cli.go`, `store/cli.go`, `web/cli.go` and `templates/cli.html`.

- **Connecting a directory:** "Connect…" under "CLI sessions" in the settings makes a key, which must have a name, and shows the `claude mcp add --scope local` command with it, once. The user runs it in a directory, and every session started there from then on connects by itself. The server is called `thoughttree-cli`, so that it does not clash with the app's own `thoughttree`; the app's agents run with `--strict-mcp-config` and never load it. The command names the app's address on this machine.
- **Keys:** `Idea.CLIKeys` holds each key's SHA-256 only. So a key cannot be shown again, and an idea has as many keys as the user made, normally one per directory. The list shows for each its name and the directory of its latest session. "Rename" changes the name: the key's sessions go by it (`CLISession.KeyName`, kept in their records for when the key is gone), unless they have a name of their own. A key without a name is refused (`ErrCLIKeyName`). "Revoke" closes the sessions that use a key at once. A key gives access to its idea only, as `store.RoleCLI`.
- **Telling sessions apart:** those of one directory share a key, so a session is one MCP session. The middleware in `mcpserver/cli.go` tells the app of it at `notifications/initialized`, or at its first tool call, and then asks it for its directory (`roots/list`). A subagent of a session counts as the session.
- **Its end:** when the MCP session ends. A CLI that was killed says no goodbye, and one that exits may not either: the server pings every 20 s and closes the session after two pings without an answer. After a restart of the app or a lost connection, claude connects again as a new MCP session, and so as a new entry. An ended session that touched no memo is forgotten (`claude mcp list` makes one for a moment); the others stay as closed until the user removes them.
- **Memos:** its changes are in the activity log and what it opens in `reads.jsonl`, both with its ID, like those of the app's agents. `input_ids` are optional, as its user asks in the CLI. Answers to a memo's questions go to the control agent; the tools say so. It can read agent memos but not change them, and has no `link_memos`.
- **The control agent** is told of memos that CLI sessions changed with its next message, once (`[note from the app: CLI sessions]`, `Idea.CLIToldAt`). It is not woken for it. A reset of the agents leaves CLI sessions alone.
- **Web:** one circle per session after those of the agents in the session bar, with the initial of its name. A small prompt sign at its corner tells it from an agent, and it has no arc, as the app knows no status or context. The connected ones come first, with a green badge; closed ones are dashed with a grey one. The name and the start are in the tooltip. The tooltip has the directory, the memos, Rename, and Remove for a closed one. In the updates sidebar a session has a chip like an agent; one that was removed is a "Former CLI session".

### Resetting the agents

The code is in `app/reset.go`. "Prune all", below the circles in the session bar (see [Pruning idle agents](#pruning-idle-agents)), starts over with new agents for one idea. It was called "Reset agents" before, and the code and this document still call it a reset. Memos, inputs, images and the layout stay.

- **Start** (`ResetAgents`): `Idea.Resetting` is set in `idea.json`, so that a stop or crash continues the reset after the restart. Subagents' queued messages are dropped; the control agent keeps its queued reports but drops queued user inputs (`Message.Input`) and "finish work". Turns in progress go on. Suspended agents stay suspended: the banner decides about them as usual.
- **During:** subagents' results and failures reach the old control agent as usual, which puts them into memos. Each of its messages ends with a note that the agents are being reset. `spawn_agent` and `send_to_agent` are refused, input to the idea gets `store.ErrResetting` (409 in `web`), and the control agent is not rotated.
- **End** (`finishResetLocked`, called whenever an agent may have become done): once no agent of the idea has a mailbox running, is `running` or is `suspended`, all its records and transcripts are moved to `dropped/<time>/`, the agents and their tokens are forgotten, as is the last rotation summary, and `Resetting` is cleared. The next input starts a new control agent with its first prompt.
- **Force cancel** (`ForceCancelAgent`), only during a reset: in an agent's tooltip it takes the place of Cancel, for running and suspended agents, the control agent included. It interrupts the turn and drops the queue like Cancel, but tells nobody, so the reset need not wait for another turn of the control agent. What the agent was doing is lost.
- **UI:** while it runs, the two prune buttons become "Pruning all… waiting for N agents" (agents running or suspended), and `#sessions` carries `data-resetting`. After each live update `live.ts` passes that on to `composer.ts` (`pauseComposers`), which makes every composer read-only, also those of cards added later: no sending, no images, and the placeholder says why. Drafts stay.

### Pruning idle agents

The code is in `app/prune.go`. "Prune idle N", below the circles and the runners in the session bar, removes the agents that have nothing left to do, at once, without a reset. It is disabled when there is none, and not shown during a reset, which refuses it.

- **Two buttons** next to each other, "Prune idle" and "Prune all", each with the number of agents it removes (the user's decision; before, it was a split button with a menu). They ask before they do it.
- **Pointing at a button marks what it removes** (the user's request), as does going to it with the keyboard. The circles get a red ring and a badge: a cross, or an hourglass if "Prune all" waits for the agent, because it is running or suspended (the user's choice among mockups). The circle that counts the inactive agents gets a red number, such as "1/2" if only some of them go. The page always holds the marks, and `input.css` shows them with `:has()`, so that they survive updates.
- **The list beside the bar** names these agents, and says which are waited for, with one hourglass in its title (the user's decision). `web/prune.go` makes it, with at most 12 names in each part, `live.ts` places it, and it shows after 0.15 seconds, so that it doesn't flash when the pointer only passes.
- **One agent:** an idle agent's tooltip has "Prune" where a running one has Cancel (`PruneAgent`, `POST /ideas/{id}/agents/{agent}/prune`). It does the same for that agent alone. The tooltip closes when its circle goes.
- **Idle** means: no mailbox running, not `running` or `suspended`, nothing queued and no current message. So `idle`, `finished`, `failed` and `cancelled` subagents, and former control agents. The idea's last control agent always stays, also when it has retired: a restart reads the summary its successor starts with from its record.
- **What happens:** their records and transcripts move to `dropped/<time>/`, laid out as after a reset (`store.PruneAgents`), and their tokens and partial transcript entries are forgotten. Memos, inputs and agents that are working stay.
- **The control agent** is told with its next message, once: `[note from the app: pruned agents]` lists the pruned subagents by ID and task, and says to start a new agent if a follow-up needs one. The list waits in `Idea.PrunedAgents`, so a restart or a rotation does not lose it; a reset clears it. `send_to_agent` to an agent that is not there says it may have been pruned.

### Stopping and restarting

The code is in `app/suspend.go`.

- What an agent still has to do is in its record and saved on every change: `queue`, `current` (the message it is working on) and the session ID, which `claude` reports as soon as it starts (`EventSession`). So a crash is handled like a normal stop. After a crash a message may arrive twice, but none is lost; saves are not synced to disk, so a power cut may lose the latest ones.
- On Ctrl-C or SIGTERM, `App.Close` interrupts all turns. Agents with unfinished work become `suspended`, and the message they were working on goes back to the front of the queue, marked `cut_off`. Until the process ends, new messages are queued but not worked on, and `spawn_agent` and `send_to_agent` are refused. On start, records left `running` by a crash are treated the same way.
- No suspended agent runs until the user chooses in the banner at the top of the idea:
  - **Resume** gives the agent the cut-off message again in the same session and asks it to check what is already done. The prompt also says that the user did not reject its last tool call, because that is what `claude` notes when it is interrupted. If `claude` had not stored the conversation yet, a new session starts. Resuming keeps to `-max-subagents`; those over the limit stay suspended, as do subagents whose tools are unknown.
  - **Leave stopped** makes a subagent `cancelled` and tells the control agent at once. The control agent itself becomes `idle` and keeps the messages it has not seen. What an agent was cut off on becomes a `note` that precedes its next message, so that it neither forgets it nor takes it up unasked. If the control agent is suspended or was left stopped, being told about subagents does not start it.
- Writing to an idea resumes its suspended control agent, but no subagents.
- The control agent cannot message or cancel a suspended subagent. Its next message lists the suspended ones when that list has changed.
- `claude` runs in its own process group, so Ctrl-C in the terminal reaches only the app. On Linux the kernel interrupts `claude` if the app dies (`agents/isolate_linux.go`); otherwise it would finish its turn while the restarted app resumes the same session.
- After `App.Close`, `main` cancels the context of all HTTP requests, which ends the event streams of open pages and CLI sessions, and closes all runners at the same time. A runner's `connect` command that doesn't end with the runner is killed after 5 s, or after up to 35 s if claude was still running there (`Executor.disconnect`). The log says what the app waits for.
- `main` takes the port before it opens the ideas, so a second start by mistake does not suspend the agents of the running app.

### Runners

The code is in `app/runners.go`; the design is in the idea's memos (runner spec e114f87f, plan 3107c4d4).

- `app.Options.Runners` is the parsed `runners.json` (package `runners`), `Options.Executors` one `app.RunnerExecutor` per `ssh` runner: an `agents.Executor` plus `Connect(ctx)`, which brings the runner up, and `CheckMCP`, which checks that agents there reach the app. Without a runners file only `host` exists, and nothing about runners reaches the agents: no `runner` parameter, no Runners section, no runner in `list_agents`.
- **Choosing:** `spawn_agent(runner)` must name a runner the idea allows (`Idea.Runners`, empty = host) that is configured; without it the idea's default applies. The control agents' MCP server is one per idea, so the enum lists that idea's runners; `spawn_agent` is replaced when they change, which the next turn (a new MCP session) sees. The agent keeps its runner (`AgentRecord.Runner`, empty for host). `send_to_agent` is refused once the idea no longer allows it. A runner's limits are permission boundaries: the control agent's prompt tells it to ask the user before it moves work that a runner doesn't allow to another one. The app doesn't enforce this.
- **Runners of type `host`** run claude on this machine through `agents.Local`, without an executor: any number of them, each with its `claude` command (`Runner.HostCommand` fills in `{workdir}`) and `approve_tools`. The one named `host` always exists; without a `claude` command it uses `-launcher`, with the tools approved. Without `approve_tools`, `--allowedTools` holds only the app's own tools, read-dirs are named in the prompt but not passed as `--add-dir` (auto mode doesn't check writes in those), and the prompt says what to do when an action is blocked. `main` checks at start that the command exists and logs it.
- **Blocked actions** (`app/blocked.go`): claude lists the calls its permission check refused in the result's `permission_denials`, and the reason in a `permission_denied` system event before. `agents` joins them into `EventBlocked`; the app keeps them in `AgentRecord.Blocked` until the agent's next turn, shows them on the agent (`!` on the circle, a list in the tooltip) and adds them to the report to the control agent, which must leave the decision to the user.
- **Config:** an agent on an `ssh` runner gets `cfg.Exec` = its executor, `cfg.Command` = the runner's `claude` argv, and the MCP URL with `127.0.0.1` (the reverse forward listens on IPv4 only). It works in the runner's `workdir` if that is set, otherwise in the app's. No launcher, no `--add-dir`/`NONO_READ_DIRS` and no read-dirs line: those are the host's.
- **The agents' port:** with `ssh` runners, `main` also listens on a free port of `127.0.0.1` that serves only `mcpserver.Handler`. The reverse forwards lead there: the port on the runner is the app's (`-addr`), so the URLs are the same, but the web UI, which has no login, can't be reached from a runner. Everything on this machine uses the app's port.
- **Waiting:** before each turn of an agent on an ssh runner the mailbox calls `Connect` outside the lock; meanwhile the agent is `running` with `Waiting` set (filled in by `App.Agents`, never stored). An error fails the turn like any other ("runner devvm did not start: …"); cancelling ends the wait. An agent whose runner is no longer configured, or has no executor, fails before it runs anything, rather than running the runner's claude on the host.
- **Restore** does not ask a remote runner whether a session exists (it would start the VM, and an unreachable one answers no); resuming a session that is gone fails visibly instead.
- **Memos** get the runner of the subagent that writes them (`Memo.Runner`, empty for host and the control agent). **Inputs:** `App.InputWith(…, InputOptions{Runner})` checks the runner and stores it on the input only when it differs from the memo's runner (on the idea: from its default); the header then says `[input … on memo …, runner devvm]`. The select under a memo keeps the user's last choice, in the browser (`web/runner.ts`); the one in the session bar goes back to the idea's default after each message.
- **Settings:** `App.SetIdeaRunners` (≥1 allowed, default allowed and configured, unconfigured names only if already allowed) and `App.SetIdeaInstructions` note the change (`Idea.SettingsChanged`). A control agent's first prompt in a new session starts with `[idea settings]`: the Runners section and `## Instructions for this idea`. A running one gets `[note from the app: idea settings]` after its next message, like link changes.
- **Settings UI** (`web/settings.go`, `templates/settings.html`): the *Settings* button next to *Updates* and *Archive* shows them in a floating panel beside the session bar (`settings.ts`). It is 768 pixels wide, or less in a narrow window, so that the memos and the wallpaper show beside it (the user's decision); its layout goes by its own width (`@container`). The first chapter has the links to the other ideas and "+ New idea" (see [An empty idea](#an-empty-idea)). All chapters are on one page, each with its explanation above its settings; a list goes to them and marks the one the user is at. The button, × and Escape close them; Escape in a text field only leaves the field. They are only hidden, so texts that are not saved stay. The canvas beside them can be used meanwhile; they close when something shows a memo, or a memo or transcript is maximised, as they would cover it. A sidebar that they cover is `inert`, and still open afterwards. The tab keeps whether they are open (`sessionStorage`), the browser the last chapter (`localStorage`). The runner rows (allowed, default, colour, description, state from `App.RunnerStatus`) are a live form that `live.ts` saves on every change (`POST /ideas/{id}/settings/runners`); unticking the default moves it to the first other allowed runner, and a refused change resets the form and shows the reason. A runner the idea allows that is no longer configured shows greyed out as *not configured*: it can be unticked, not made the default. The effort levels of the subagents and of the control agent are saved the same way, each on its own (`POST /ideas/{id}/settings/effort`). The instructions are a Quill editor without images (`composer.ts`, `data-composer="instructions"`), saved with its button or Ctrl+Enter (`POST /ideas/{id}/settings/instructions`), which live updates leave alone. Below it, the instructions for subagents are rows (`instructions-cards`), those for all runners first. A row opens a form in its place, from a template, with the runners it applies to; the list is live, except while a form is open in it (`POST /ideas/{id}/settings/subagent-instructions[/{card}[/delete]]`). *All runners* is stored as such (`SubagentInstructions.All`), so it covers runners added later; others are stored by name. `App.SetSubagentInstructions` checks them. A new idea starts with what `new_idea` in `runners.json` says. Broken rules wrap `store.ErrRunnerNotAllowed` (= `app.ErrRunnerNotAllowed`), which the web UI answers with 400 and the reason. With only host configured, the settings have no runner rows. Runner states reach the UI as `runners.Status`, which `main`'s executor adapter fills from `remote.Status` (`app.RunnerStatuser`), so that neither `app` nor `web` depends on `remote`.
- **Agent bar** (`app/runnerstate.go`, `web/legend.go`, 81ed729a): each circle is in its runner's colour (`runners.Color`, palette P1: `-500` while running, `-200` otherwise, a dashed empty circle while `Waiting`); the arc keeps the status (the runner's colour while running, green finished, red failed, grey otherwise, amber near the limit), so finished and failed differ only by their arc. The circles are grouped by runner, with the runner's name below them; runners without agents come last (`App.IdeaRunnerStates`, `runners.IdeaRunner`: those the idea allows, then those its agents still run on). Pointing at a name shows its state (`App.RunnerStatus`), the runner and claude versions from the hello, the last error, and *Stop runner*. That button asks first (`data-confirm`), then `POST /ideas/{id}/runners/{runner}/stop` calls `App.StopRunner`, which always runs the stop command (through `app.RunnerStopper`, which `main`'s adapter gets from `remote.Executor.Stop`) and shows the runner as *stopping* meanwhile. With only host, as in the sandbox of `nthoughttree`, which hides `runners.json`, there is one group without a name, in host's colour (the user's decision).
- **Naming a runner** (`runnerLabel` in `web/runner.go`): the runner selects, the agent chips and the tooltip head all show its name in its colour (`Color.Text`), grey if it is no longer configured. A dot in a chip means that the agent is working; it is in the runner's colour too. The control agent's chip and those of CLI sessions name no runner, and with only host configured no chip does.

### MCP

Each agent gets a random bearer token (kept in memory; a new one per process, passed on every call through `--mcp-config`). The token decides the agent, its idea, and its tools. Tools (inputs are JSON objects):

| Tool | Input | Output | Who |
|---|---|---|---|
| `get_idea` | `archived` (optional) | title, idea inputs (with IDs), memos (id, title, links, `archived_at`, `archived_by`) | all |
| `get_memo` | `memo_id`, `archived` (optional), `since_version` (optional), `heading` or `outline` (optional) | the memo (version, Markdown content, status, questions, links, inputs with IDs, `archived_at`, `archived_by`), archived or not; with `since_version`, unchanged parts left out | all |
| `search_memos` | `query`, `archived` (optional) | matching memos (id, title, links, `archived_at`, `archived_by`, `matches`: lines with their chapter) | all |
| `get_image` | `name` (or the whole URL) | the image | all |
| `add_image` | `path`, `alt` (optional) | `command` (`curl`, prints the Markdown reference) | subagents |
| `add_file` | `path` | `command` (`curl`, prints the Markdown link) | subagents |
| `get_file` | `name` (or the whole URL) or `memo_id` | `size`, `version` (of a memo), `command` (`curl`, prints the path it saved to) | subagents |
| `create_memo` | `title`, `content` or `from_result` (a subagent's ID), `link_to` (memo IDs, optional), `status`, `questions` (optional) | `memo_id`, `version` | control |
| `update_memo` | `memo_id`, `version`, `title` (optional), `content`, `status`, `questions` (optional) | new `version`; refused if the memo changed since `version` | control |
| `link_memos` | `a`, `b` | ok | control |
| `archive_memos` | `memo_ids` | `archived`, `already_archived` (IDs); nothing is archived if an ID is unknown | control |
| `spawn_agent` | `task` (short label), `inputs` (input IDs), `note`, `result_in` (see Placeholders under [Memo layout](#memo-layout)), `tools` (built-ins), `memo_id` (optional), `runner` (enum of the idea's allowed runners; only if runners besides host are configured), `model` (optional: `opus`, `sonnet` or `haiku`), `effort` (optional: one of `agents.EffortLevels`) | `agent_id` | control |
| `send_to_agent` | `agent_id`, `inputs` (input IDs), `note`, `result_in`, `handover`, `stop_running`, `effort` (optional) | what became of the message | control |
| `list_agents` | — | records (id, task, status, memo, tools (built-in ones of a subagent), context, runner, model, used_model, effort, waiting, unread_messages; while running also turn_running_for, last_activity_ago and running: tool calls under way and background commands, see `App.Doing`) | control |
| `cancel_agent` | `agent_id` | ok | control |
| `finish_work` | `summary` | ok | control |

Subagents get `create_memo` and `update_memo` with `status`, `summary` and `questions` (see Subagent results) and `content_file` (see Files), and `edit_memo`: `memo_id`, `edits` (`{old, new, replace_all}` list), `tables` (`{heading, table, merge, add_rows, after, drop_rows, drop_columns}` list, see [Status, questions and partial edits](#status-questions-and-partial-edits)), `title`, `status`, `summary`, `questions`; it returns the new `version` and the changed passages. For both roles, the three also take `input_ids` (required, may be empty), `changes` (`{heading, note}` list) and `minor`, see Replies to inputs under [Memo activity](#memo-activity).

Links are `{id, archived}` records. Without `archived: true`, `get_idea` and `search_memos` leave out archived memos, and all three leave out archived links, so the agents see an idea as if archived memos were gone. Archived memos cannot be changed; the descriptions of the tools say so.

Built-ins a subagent may get: `WebSearch`, `WebFetch`, `Read`, `Glob`, `Grep`, `Write`, `Edit`, `Bash`. Others are refused.

### Live updates

`app` publishes an event per idea whenever a memo, its position or size, whether it was seen, an input or an agent record changes. `web` serves them as server-sent events at `GET /ideas/{id}/events`; `live.ts` fetches the page again and takes over what changed:

- Elements marked `data-live` (the link lines, the head and body of each memo card, the banner about suspended agents, the circles, graph and rings of the session bar, the buttons on the canvas, the lists of the updates and archive sidebars) are replaced as a whole if they differ. They keep their scroll position, also that of elements marked `data-scroll` in them, and images that are already loaded.
- Memo cards, marked `data-memo`, are matched by the memo's ID. An existing card gets its new position, size and border, and stays maximised if it was; new cards are added, and cards of memos that are gone are removed.
- The composers are never replaced, so drafts, the cursor, the focus and undo survive. Anything that holds a composer must not be `data-live`.
- While a memo is dragged or resized, updates wait.
- Forms marked `data-stay` (the buttons in the banner about suspended agents, "Prune idle", "Prune all", and Cancel and Force cancel in the tooltip) are sent through `fetch`, as loading the page again would lose the drafts. The update that follows shows what they did. If sending fails, the reason is shown in a dialog.
- When the user has sent an input to a memo, neither the memo nor the canvas scrolls (the user's decision): one often goes on reading where one was. "To bottom" leads to the new input.

### Sessions and transcripts

A bar on the left, the session bar, takes the whole height of the window; there is no top bar (the user's decisions). Its template is `web/templates/bar.html`; in a low window, the classes there say in which order the groups give way. From top to bottom it has the logo, the idea's title and the buttons for the sidebars and the settings (`bar-head`); the control agent, with its status and the field to write to it, "Message the control agent…" (the user's decision), whose messages are the inputs on the idea; the circles of the other agents by runner, which scroll when there are many, and "Prune idle" and "Prune all" in one group; the trail of followed links, while there is one; the minimap (the user's decision), which fills its group, whose frame of the view has the same round corners as the group (also the user's decision), and for which a high canvas is squeezed (its memos are only drawn again when the canvas changes, not while the window is resized), and which gets lower and then goes if the height is needed for the other groups, such as for a long message, but can't be closed (the user's decision), and while the user drags in it, the rest of the bar is hidden (`data-steering`, also the user's decision), so that the memos behind it show, and is back at once when they let go; the usage limits with the output graph next to them; the buttons to zoom and to arrange the memos (the user's decision); and the lock. What opens from it opens to its right, the sidebars and the settings too. The bar lies over the canvas and is out of view while it is not in use, see below. It is a sheet of frosted glass, which blurs the memos and the wallpaper behind it. While it is open, its groups are light panes on darker glass; the edge that stays in view when it is closed is plain glass (the user's choices among mockups). Greys on the glass are mixed with what is behind them (`#agent-bar` in `input.css`). None of its groups has a `backdrop-filter` of its own: what is fixed to the window or placed beside the bar from inside a group would then go by the group.

The circles are the idea's agents: the current control agent in a group of its own, then the others in a group for each runner, the latest change first (`AgentGroups` in `web/legend.go`). Only the running ones show, and a circle that counts the others: these show while the user points at the group (`inactive.ts`). A running agent's circle is solid and pulses. Around each circle, an arc shows the agent's context budget, filled as far as it is used; from 80% on it is amber. The budget is the context size at which the control agent is replaced (`-rotate-at`) or a subagent's conversation is compacted (400k). Pointing at a circle opens a tooltip with the agent's transcript, which follows along while the agent works; a click pins it. While it is open, another circle has to be pointed at for 150 ms to take over, as the pointer passes other circles on its way to the tooltip. Its head lists the memos the agent changed and read (see Memo activity).

- **The session bar slides out of view** (`slide.ts`, at the user's request), so that the canvas has the whole width of the window. Only a strip at its right, `--bar-edge`, stays at the left edge, without any content. Pointing at the edge slides the bar in, over the memos; 0.15 seconds after the pointer has left, it slides out. The leftmost memos start 72 pixels from the left edge of the canvas (`canvasPaddingLeft`), which leaves 60 beside the closed bar; above the topmost ones, there are 40.
  - It stays while it is in use without the pointer (the user's decision): while the cursor is in its message field and the message isn't sent, while Updates, Archive, the settings, a transcript or one of its menus is open, while the pointer is held down in it, and while the Tab key has brought the focus there. A maximised transcript doesn't count.
  - Escape closes it (the user's request), also while the pointer is on it; it then opens again once the pointer comes back to the edge. Each press closes one thing: first what lies in front of the bar, such as a transcript or a menu, then the settings or a sidebar, then the bar, and only then what is behind it, such as a maximised memo. From the message field it closes the bar at once and keeps the draft, but while the settings or a sidebar are open, it only leaves the field.
  - Holding Ctrl alone for 0.2 seconds shows it too, until Ctrl is let go (the user's decision), also while writing. If another key, a click or the wheel comes first, it stays away, so that Ctrl+C or zooming doesn't make it flash. If it is in use when Ctrl is let go, or the pointer is on it, it stays. Leaving the window counts as letting go. Ctrl and the wheel don't zoom the page over the bar.
  - **The lock** (`bar-lock`, `barlock.ts`, at the user's request), a switch in the last group, keeps it open. The canvas area then starts 268 pixels further right (`--bar-out`), so the memos keep their distance from the bar, and "Reset layout" has less width for its columns. Locking moves no memo on the canvas: it doesn't reset the layout. Ctrl does nothing then, Escape only leaves a field in the bar, and the bar stays while the user drags in the minimap. The switch is between a panel with a dashed edge and a solid one, and is on while the bar is locked (the user's choice among mockups). Neither panel is ever grayed out (the user's decision): only the switch and the green of the solid panel show the state. The browser keeps the choice for all ideas. In windows narrower than 768 pixels, where hardly one memo would fit beside the bar, the lock has no effect and its switch is hidden.
  - Its contents react to the pointer only once that has moved after the slide (`data-ready`). Else the transcript of the agent that comes to lie below the pointer would open.
  - While it is out of view, badges on its edge show what runs (the user's choice among mockups): an empty one for the control agent, and one with the number of running agents for each runner that has some, in the runner's colour (`BarBadges` in `web/legend.go`). Each is level with the first circle it stands for (`badges.ts`). If that is scrolled out of view, the badge stays at the end of the list, so that no running agents go unnoticed. The edge bulges around them: the frosted glass and the outline of the bar go on around each badge (the user's requests). They have no shadow.
- **Messages to an agent** show as boxes in the colours that inputs and answers have on memos, each with a line above it that says who it is from: the user's inputs on amber ("You on" and the memo's chip), agents' results on green ("Result from" and the agent's chip, with the changed memos and their summaries), and the control agent's note on grey.
  - The transcript stores the message as the agent got it, one text. `web/prompt.go` takes it apart again by the headers that `app` writes, so a change to these formats must be made in both. Users paste such headers too, so it takes an input's header for one only if the text of the stored input follows it word for word.
  - Whatever it does not recognise, such as failures and the app's other notes, stays a folded green row with the raw text.
- **Thoughts** are in white boxes with a grey border, below the line "Thought". While one is being written, the line says "Thinking…" and all of it shows.
- **Tool calls** are in white boxes too, below the line "Tool X called". Collapsed, a box has what the call is about (the task for `spawn_agent`, the receiver's chip for `send_to_agent`, else the main argument) and the user inputs it passes on by ID. *Show all* adds the rest of the call's input, without the inputs' IDs, and its result. The error of a failed call shows even when collapsed.
  - `live.ts` moves each result into its call by the call's ID, as parallel calls finish in any order.
  - The line says ", still running" while the agent runs, the call has no result and no later step has begun.
- **Show all:** inputs, results, notes and thoughts longer than about four lines are cut in the browser (`clip.ts`), never on the server. The button is always at the lower left.
- The area of the usage limits and the output graph (the user's choices among mockups) is 72 pixels high, or 56 in windows up to 640 high, and split by the golden ratio: the graph fills the lower part, and the limits' texts are in the upper one. At each side, over the whole height and on top of the graph, a vertical line shows one of the account's usage limits, 5 hours on the left and the week on the right. It fills from the bottom: amber from 80% on, red when used up. Each limit's text is beside its line, mirrored: "23% 5h" on the left and "7d 42%" on the right (the user's decision). Pointing anywhere at the area shows the details of the limits and of the graph in one panel, to the right of the bar (both the user's decisions). The limits are on its left: when they reset, how much of their time has passed, and the weekly limits of single models. The graph is beside them and not below, so that the panel also fits in a low window. `app` reads the limits (`agents.ReadLimits`) when a page starts listening for changes and then every minute, but not while no page is open. If that fails, the last reading stays; from 10 minutes on, the lines and their texts are faded, and its age is between them.
- The graph shows how many output tokens all agents of the idea together produce per minute: a bar for each of the last 60 minutes of the clock, the running one paler, and as a number on it the last 60 seconds. The control agent's part of a bar is dark green, the others' light green, and the bars fade towards the top, so that the number and the lines can be read on them. The panel shows it larger, with the value of each minute, the busiest one and the sum.
  - `app` remembers every finished API call for an hour, with its start, its end and all four token counts (`app/rate.go`), so that the graph could count something else. This is only in memory: the graph starts empty after a restart.
  - `web` spreads a call's output evenly over the time from the first to the last piece of the answer. The output is only known when the answer is complete, so the bars of a long answer appear afterwards. The finished calls of a cancelled turn count; the one that was cut off does not, as its usage is never reported.
  - A change of the idea is published for each finished call. While no agent works, the change after each reading of the limits (every minute, also if it fails) moves the bars on.
- `agents` reads `claude`'s `stream-json` output and calls `Config.OnEvent` for text, thinking, tool calls and results, at the start of each API call for the context size, and at its end for its token counts. While a block is being written, it sends partial events with the text so far.
- `app` appends complete entries to the agent's transcript in the idea's folder, together with the prompts it sent and the reason a turn ended early. The entry being written is only kept in memory. Transcript changes have their own subscription per agent, so they do not make the whole page refresh.
- `web` streams a transcript as HTML at `GET /ideas/{id}/agents/{agent}/transcript` (server-sent events `head`, `entries`, `partial`, `background` and, if it has helpers, `helpers`). The event ID is the offset in the transcript file, so a browser that reconnects misses and repeats nothing.
- **Commands in the background:** while an agent has any, its tooltip has a bar at the bottom, above that of the helpers, with their number and how long the oldest has been running. Pointing at it lists them over the end of the transcript, after 200 ms, as the bar is on the way from the circle into the tooltip. They come from `App.BackgroundCommands`, which is only in memory (`app/doing.go`), as a `background` event. Helpers are left out, as they have their own bar, and so is the bar while the tooltip shows a helper.
- **Status:** the tooltip of an agent, helper or CLI session shows it as a pill centred on the line below its head, like a memo's (`tip-status`). Without memos listed below that line, it is the line above the transcript.
- **Waiting for background:** when an agent has answered and only commands or helpers in the background keep its turn open, the tooltip and the circle's label say "waiting for background" instead of "running". `agents` reports it as `EventWaiting`; `App.Agents` sets `AgentRecord.WaitsForBackground`, which is not stored. The status itself stays `running`.
- The first entry of each step (API call) also stores the context size at the step's start, and that of the step before. The transcript shows it below the time, with the share of the budget and the growth on hover. What a prompt or a tool result added is only known at the next step, so they have no size of their own. Entries from before this was stored have none.
- **Compaction:** when `claude` compacts an agent's conversation (see `AutoCompact`), the transcript has a line across it, like the one where a new session begins after a handover, with the context size before. While it compacts, which takes from seconds to minutes, the line is the entry being written. `agents` reports both as `EventCompaction`, from `claude`'s `status` and `compact_boundary` messages. For a helper, `claude` prints neither, only the message with the summary, so its line comes afterwards and without the size. The size after compaction is not on the line, since `claude`'s figure leaves out the system prompt and tools: the next step shows the real one. A failed compaction leaves a red line with the reason.
- The stored form is our own (`store.TranscriptEntry`), one JSON object per line, not `claude`'s: it does not depend on its format and leaves out what is not shown.
- While a turn runs, `app` keeps the new context size in memory and publishes a change of the idea, so the gauge follows along. It saves the record only when the turn ends, as saving changes `Updated` and with it the order in the bar.
- Turns from before transcripts existed are not recorded.

### `web.Backend`

```go
type Backend interface {
	Ideas() ([]store.Idea, error)
	Idea(id string) (store.Idea, error)
	CanvasMemos(ideaID string) ([]store.Memo, error) // with the user memos
	UserMemo(ideaID, memoID string) (store.UserMemo, error)
	CreateUserMemo(ideaID string, p store.Position) (store.UserMemo, error) // near p
	SaveUserMemo(ideaID, memoID string, version int, title, content string) (store.UserMemo, error)
	AddUpload(ideaID string, f store.Attachment) (url string, err error) // an image if it has no name
	Layout(ideaID string) (store.Layout, error)
	Unread(ideaID string) (store.Unread, error)              // the agents' changes the user has not seen
	Activities(ideaID string) ([]store.Activity, error)      // what agents did to memos, the oldest first
	Reads(ideaID string) ([]store.MemoRead, error)           // which agents opened which memos, the oldest first
	Agents(ideaID string) ([]store.AgentRecord, error)
	ContextBudget(role string) int                            // in tokens
	Limits() agents.Limits                                    // of the user's account; empty if there are none
	Calls(ideaID string) []agents.Call                        // the model calls of all agents that ended in the last hour
	// The text is Markdown and refers to the images by their keys, which the app replaces by URLs.
	StartIdea(text string, images map[string][]byte) (store.Idea, error)                      // creates the idea and sends the text to a new control agent
	Input(ideaID, memoID, target, text string, images map[string][]byte) error                // memoID "" for idea-level input
	Image(ideaID, name string) (store.Image, error)
	File(ideaID, name string) ([]byte, error)
	CancelAgent(ideaID, agentID string) error
	ResetAgents(ideaID string) error                          // see Resetting the agents
	Resetting(ideaID string) (waiting int, ok bool)           // waiting: agents running or suspended
	ForceCancelAgent(ideaID, agentID string) error            // only during a reset
	PruneAgents(ideaID string) error                          // see Pruning idle agents
	PruneAgent(ideaID, agentID string) error                  // one idle agent
	Prunable(ideaID string) []string                          // the agents PruneAgents would drop
	ResumeAgents(ideaID, agentID string) error                // suspended agents; agentID "" for all
	LeaveStopped(ideaID, agentID string) error                // likewise
	CannotResume(ideaID, agentID string) string               // why not; "" if it can be resumed
	MoveMemo(ideaID, memoID string, p store.Position) error
	ResizeMemo(ideaID, memoID string, size store.Size) error
	SeeMemo(ideaID, memoID string, version int) error
	ArchiveMemo(ideaID, memoID string) error
	UnarchiveMemo(ideaID, memoID string) error
	Bookmarks(ideaID string) ([]string, error)                // the memos the user bookmarked
	BookmarkMemo(ideaID, memoID string, on bool) error
	Looks(ideaID string) ([]string, error)                    // the memos the user marked as "have a look"
	MarkLook(ideaID, memoID string, on bool) error
	Highlights(ideaID string) (store.Highlights, error)       // what the user highlighted in the memos
	ChangeHighlights(ideaID, memoID string, add *store.Highlight, remove []string) error
	RenameIdea(ideaID, title string) error                    // refuses an empty title
	QuickReplies() ([]string, error)                          // of all ideas
	SetQuickReplies(replies []string) error                   // leaves out empty ones and repetitions
	Wallpapers() (store.Wallpapers, error)                    // of all ideas
	AddWallpaper(title string, data []byte) error             // and shows it
	SetWallpaper(name string, brightness int) error           // "" for the dots
	RepeatWallpaper(name string, on bool) error               // or fill the window with it
	DeleteWallpaper(name string) error
	WallpaperImage(name string) (store.Image, error)
	ResetLayout(ideaID string, keepSizes bool, columns int, heights map[string]int) (before store.Layout, err error) // places all memos automatically, and drops their sizes unless keepSizes; before is nil if nothing changed
	SetLayout(ideaID string, l store.Layout) error            // undoes ResetLayout
	Subscribe(ideaID string) (events <-chan struct{}, cancel func())
	CLISessions(ideaID string) ([]store.CLISession, error)    // see CLI sessions; the oldest first
	RenameCLISession(ideaID, id, name string) error           // "" for the name of its key
	RemoveCLISession(ideaID, id string) error                 // a closed one; id "" for all closed ones
	AddCLIKey(ideaID, name string) (command string, err error) // the command that connects a directory, with a new key in it
	RenameCLIKey(ideaID, keyID, name string) error            // its sessions go by it
	RevokeCLIKey(ideaID, keyID string) error                  // closes the sessions that use it
	Transcript(ideaID, agentID string, offset int64) (entries []store.TranscriptEntry, partial *store.TranscriptEntry, next int64, err error)
	SubscribeTranscript(ideaID, agentID string) (events <-chan struct{}, cancel func())
}
func Handler(b Backend) http.Handler
```

Routes: `GET /` (redirect to the newest idea; creates one if there is none), `POST /ideas` (redirect to an empty idea), `GET /ideas/{id}`, `POST /ideas/{id}/inputs`, `POST /ideas/{id}/user-memos`, `GET` and `POST /ideas/{id}/user-memos/{memo}`, `POST /ideas/{id}/uploads`, `POST /ideas/{id}/preview`, `GET /ideas/{id}/images/{name}`, `GET /ideas/{id}/files/{name}`, `POST /ideas/{id}/memos/{memo}/position`, `POST /ideas/{id}/memos/{memo}/size`, `POST /ideas/{id}/memos/{memo}/seen`, `POST /ideas/{id}/memos/{memo}/archive`, `POST /ideas/{id}/memos/{memo}/unarchive`, `POST /ideas/{id}/layout/reset`, `POST /ideas/{id}/layout`, `POST /ideas/{id}/agents/{agent}/cancel`, `POST /ideas/{id}/agents/{agent}/force-cancel`, `POST /ideas/{id}/agents/reset`, `POST /ideas/{id}/agents/prune`, `POST /ideas/{id}/agents/{agent}/prune`, `POST /ideas/{id}/agents/{agent}/resume`, `POST /ideas/{id}/agents/{agent}/leave`, `POST /ideas/{id}/suspended/resume`, `POST /ideas/{id}/suspended/leave`, `GET /ideas/{id}/agents/{agent}/transcript`, `GET /ideas/{id}/agents/{agent}/helpers/{helper}/transcript`, `POST /ideas/{id}/agents/{agent}/helpers/{helper}/stop`, `GET /ideas/{id}/events`, `GET /static/`.

Quick replies: `POST /settings/quick-replies` (`replies`, one per line).

Wallpaper: `GET /wallpapers/{name}`, `POST /settings/wallpaper` (`name`, empty for the dots, and `brightness`, in percent, negative to darken it), `POST /settings/wallpapers` (`image`, a file), `POST /settings/wallpapers/{name}/repeat` (`repeat`, `true` or `false`), `POST /settings/wallpapers/{name}/delete`.

CLI sessions: `POST /ideas/{id}/settings/cli` (`name`; answers with the command, as text), `POST /ideas/{id}/settings/cli/{key}/rename` (`name`), `POST /ideas/{id}/settings/cli/{key}/revoke`, `GET /ideas/{id}/cli/{session}` (server-sent events with the tooltip), `POST /ideas/{id}/cli/{session}/rename` (`name`), `POST /ideas/{id}/cli/{session}/remove`, `POST /ideas/{id}/cli/remove` (all closed ones).

### Tests

Tests do not call the real `claude`. `agents` tests use a fake `claude` (the test binary re-executed with an env var, printing canned JSON). `app` tests use a fake session starter behind a small interface. The browser scripts have no automated tests.

### Claude Code CLI behaviour (checked with claude 2.1.336)

- `total_cost_usd` is cumulative for the session, also after `--resume`; a fork starts from the original's total.
- On SIGINT, `claude -p` exits 0 within about a second with `is_error: true`, `subtype: "error_during_execution"`, the session ID and zero usage. The partial answer stays in the transcript.
- SIGINT also ends a Bash command that is running. The transcript then says that the user rejected the tool use and wants `claude` to stop and wait (checked with 2.1.341).
- If only its output pipe is closed, as when the app dies, `claude` finishes its turn. Killed with SIGKILL, it leaves a running Bash command behind (checked with 2.1.341).
- Interrupted right after the init message, it may leave a transcript without a user message. `--resume` then fails with "No conversation found" (checked with 2.1.341).
- With `--include-partial-messages`, each API call is a `message_start`, a `message_delta` whose usage holds the final, cumulative counts, and a `message_stop`. These add up to the result's `usage`. The `assistant` lines (one per content block) and `message_start` have only a preliminary output count (checked with 2.1.341).
- Thinking blocks come without their text unless the setting `showThinkingSummaries` is on; with it they hold a summary (checked with 2.1.341).
- `--resume` keeps the system prompt, tool descriptions and fields the session started with; a tool that is new is added. With `--system-prompt-snapshot off` they are those passed now, also for a session started without it (checked with 2.1.355).
- `--tools ""` leaves only the internal `StructuredOutput` tool.
- An unreachable MCP server does not fail the call; it shows as `status: "failed"` in the init message. So does one that refuses the token. `claude` waits at least 8 s for a slow one. A session started without the server gets its tools when it is resumed with it (checked with 2.1.358).
- With `--input-format stream-json`, `claude` reads further user messages from stdin during a turn, after the running tool call, or at once if only background commands are left. With `--replay-user-messages` it prints each one with `isReplay` and its `uuid` when it reads it. Messages written before stdin was closed are still read. Each answer has a `result` line with the usage of that answer alone, but the cumulative cost (checked with 2.1.353).
- Control requests on stdin (checked with 2.1.353): `background_tasks` moves running commands to the background, `interrupt` ends the current answer with `error_during_execution` and goes on with the next message, `stop_task` with a `task_id` stops a background command. `system` lines report commands: `task_started` (only after about 3 s for foreground ones), `task_updated`, `task_notification`, `background_tasks_changed`. Like `get_usage`, these were not found in the documentation.
- On SIGINT with open stdin, `claude` exits without reading the messages that wait (checked with 2.1.353).
- The control request `get_usage` is answered without a prompt (checked with 2.1.341). It was found in the binary, not in the documentation, so it may change.
- Transcript folders: every character of the resolved working directory that is not a letter or digit becomes `-`; names over 200 characters get a hash suffix.
- In auto mode (checked with 2.1.353), Write and Edit skip the check when they are in `--allowedTools`, and also in the working directory and `--add-dir` directories, even against `hard_deny`. A blocked call gives a `system`/`permission_denied` event with the reason, and is listed in the result's `permission_denials`, which covers only that exchange, also after `--resume`. The turn still counts as a success.
- `autoMode` rules are not read from project settings. Of several `--settings`, only the last one counts (checked with 2.1.353).
- `scripts/nagent` cannot run inside the `nclaude` sandbox (nested nono cannot bind its proxy); when the app itself runs in `nclaude`, start it with `-launcher ''`. `nthoughttree` does that: it runs the app in the same sandbox as `nclaude` (`nono/sandbox.sh`), and the subagents inherit it.
