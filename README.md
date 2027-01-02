# thoughttree

## Introduction by the Author

I want to share the goal behind this before the agents take over in the following chapters and give you an overview of the app.

Two kinds of parallel work emerge when working with agents through the chat interface. One is tracking multiple agent chats. Frequently you don't remember what a conversation was about and have to scroll back up to find the relevant messages. The other starts as soon as an agent brings up questions and findings related to your goal. Often they're worth looking at, and you either immediately digress or track the issue for later.

Thoughttree is a place where each piece of work is visible in its latest state. It reduces cognitive load when working on many things in parallel, when fleshing out ideas from rough sketch to detailed concept and when taking detours to related topics. The central concept is a *Memo*, a length of text (and images, diagrams, tables, ...) which agents create and edit. Memos can be linked or split into smaller memos as required.

Which agent works on what is orchestrated by a single "control" agent. During my work with thoughttree it did well. If your task requires more, tell the control agent what agent / how many agents should do the work and how they should coordinate. The control agent can also help you organize your memos.

Enjoy!

PS: If it's useful, make it also bring you joy by choosing a custom wallpaper through the settings :)

## What it is

Work on an idea together with AI agents. You ask, agents research and build, and every result becomes a **memo** on a canvas. You answer right on the memo it is about, so the idea grows as a graph instead of one long chat.

![A canvas with five linked memos about building a treehouse](docs/images/graph.png)

thoughttree is a web app that runs on your own machine. Its agents are [Claude Code](https://claude.com/claude-code) sessions.

[How it works](#how-it-works) · [What else it can do](#what-else-it-can-do) · [How it fits together](#how-it-fits-together) · [Install it](#install-it) · [Set it up](#set-it-up)

## How it works

The example is a family that wants to build a treehouse.

### 1. Start with an idea

A new idea is an empty canvas. Click anywhere on it and choose **Add Memo**.

![An empty canvas with a menu where it was clicked: Add Memo and Add Note to self](docs/images/empty-canvas.png)

Then write down what the memo should be about. A question is enough.

![A new memo with a question about a treehouse typed in it](docs/images/add-memo.png)

Or write to the control agent, which the next step introduces: point at the left edge of the window, and a bar with its message field opens.

### 2. Agents go to work

Each idea has one **control agent**. It manages the **subagents**, which research, write or code: it splits up the work, starts a subagent for each part, passes your messages on to the right one, and can stop them. The bar on the left shows all of them. A dashed memo marks the place where a result will appear.

![A dashed, empty memo, and two agents in the bar on the left](docs/images/agents-working.png)

### 3. The result is a memo

A memo is a short text on one part of the idea, with tables, lists, images or diagrams. Its status says whether an agent replied, built something, or is waiting for you.

![A finished memo that lists what a treehouse needs](docs/images/first-memo.png)

### 4. Write on the memo

To go on, write on the memo you mean. The agents then know what you are talking about. You don't have to wait for them: write on other memos meanwhile, and several agents work at once.

![The same memo, with a message and a pasted sketch of the oak at its bottom](docs/images/write-on-memo.png)

New results become new memos, linked to the one they grew from. That is how you get the graph at the top of this page.

### 5. Agents ask you

If an agent needs a decision, it puts its questions at the top of the memo. **Reply** quotes a question in your answer.

![A memo with two questions for the user](docs/images/questions.png)

### 6. The memo changes with your answer

The agent updates the memo instead of adding to a chat, so the memo always says what holds now. Below your message you see what it changed.

![The end of the memo: the answers, and below them what the agent changed](docs/images/answered.png)

## What else it can do

### Watch an agent work

Point at an agent in the bar to see what it thinks, which tools it uses and which memos it has read. You can stop it there, too.

![The transcript of an agent that compares platforms](docs/images/transcript.png)

### Catch up

**Updates** lists your messages and what the agents made of them. Memos you haven't seen yet have a violet frame, like the one in step 5.

![The list of updates beside the canvas](docs/images/updates.png)

### Follow links

Agents link to other memos and to chapters right in the text. Click a link, and the canvas moves to that memo. So you find your way through a large idea by reading, without searching for anything.

![A memo with links to other memos in its text, and the breadcrumb in the bar on the left](docs/images/links.png)

> **The breadcrumb:** the bar on the left shows the memos and chapters you came through. Click one to go back to where you were reading. The Back button of your browser goes back from memo to memo, too.

### Read long memos

Maximise a memo, or split it to read two chapters side by side. Agents can draw diagrams, attach files and link to lines in your source code.

![A build plan in two areas: a diagram on the left, a chapter on the right](docs/images/split.png)

### Quote and highlight

Select words in a memo to quote them in your message, or to highlight them for yourself.

![Selected words with the buttons Quote and Highlight](docs/images/highlight.png)

### Keep notes of your own

A memo of your own is blue. Agents neither see nor edit it. Click the background of the canvas and choose **Add Note to self**.

![A blue memo that only the user sees](docs/images/user-memo.png)

### Tidy up

Drag memos where you want them, or have them arranged for you. Archive the ones you are done with; you can restore them at any time.

![The archive with one memo](docs/images/archive.png)

### Tell agents how to work

In the settings, give each idea its own instructions. You also choose there how thoroughly agents think and where they may run.

![The settings with instructions for the agents](docs/images/settings.png)

### Connect your own Claude sessions

A Claude Code session that you start in a terminal or an editor can read and write the memos of an idea as well. **Connect…** in the settings shows the command for it.

## How it fits together

```mermaid
flowchart TB
  you(["You, in the browser"]) <--> app

  subgraph machine["Your machine"]
    store[("<b>Idea store</b><br/>files in ~/ideas")]
    app["<b>thoughttree</b><br/>web page and MCP server"]
    control["<b>Control agent</b><br/>Claude Code"]
    subs["<b>Subagents</b><br/>Claude Code"]
    store <--> app
    app <-- "MCP" --> control
    app <-- "MCP" --> subs
  end

  subgraph server["Another machine (optional)"]
    helper["<b>thoughttree runner</b><br/>the same program"]
    remote["<b>Subagents</b><br/>Claude Code"]
    helper -- "starts" --> remote
  end

  app -- "ssh" --> helper
  remote -- "MCP, through ssh" --> app
```

- **thoughttree** is a single program. It serves the web page, keeps the ideas and starts the agents.
- **The idea store** is a directory of plain files. Agents change it only through thoughttree.
- **Claude Code** runs as the control agent and as the subagents, each in a session of its own.
- **MCP**, the protocol that gives Claude tools, is how agents reach the idea: they read and write memos with the tools that thoughttree offers. The control agent also asks for subagents that way, and thoughttree starts them.
- **`thoughttree runner`** starts and stops Claude Code on another machine. It is the same program: a small script copies it there, and thoughttree runs it over ssh. On your own machine it isn't needed.

## Install it

1. Install [Go](https://go.dev/dl/) 1.21 or newer. It downloads the version that `go.mod` asks for by itself.
2. Install [Claude Code](https://claude.com/claude-code), then run `claude` once to log in. The agents use your account and count towards its limits.
3. Clone this repository and install the app from its root. This puts `thoughttree` into `~/go/bin`, which should be in your `PATH`:

   ```sh
   go install .
   ```

4. Start it in the folder the agents should work in, and open <http://localhost:8080>:

   ```sh
   thoughttree -ideas ~/ideas
   ```

   `-ideas` is the directory your ideas are stored in, as plain files. Keep it outside the folder the agents work in.

If you stop the app while agents are working, it asks at the next start whether they should go on.

## Set it up

### Choose where agents run

A **runner** is a place where subagents run, and the command that starts Claude Code there. At the first start, the app asks whether to set one up for you:

- **`y`:** agents run on your machine in Claude's auto mode, **without a sandbox and with your rights**. The question lists what that gives them access to.
- **`N`:** you write the configuration yourself, as below.

The runners are in `~/.config/thoughttree/runners.json`. Restart the app after you change the file. Delete it to be asked again.

The control agent is not affected: it always runs on your machine, but it can only use the app's own tools, no files and no commands.

#### Example: Claude's auto mode on your machine

This is about what `y` sets up. Claude checks risky actions itself and blocks some of them. It can be wrong, and nobody asks you first.

```json
{
  "runners": {
    "host": {
      "type": "host",
      "description": "my machine, without a sandbox",
      "use_for": "everything",
      "claude": ["claude", "--permission-mode", "auto"]
    }
  }
}
```

The runner called `host` always exists. The control agent reads `description` and `use_for` to choose a runner for each task.

#### Example: another machine over ssh

Here, agents can also work on a server called `dev.example.com`, in `/home/dev/project`:

```json
{
  "runners": {
    "host": {
      "type": "host",
      "description": "my machine, without a sandbox",
      "use_for": "web research and writing",
      "claude": ["claude", "--permission-mode", "auto"]
    },
    "server": {
      "type": "ssh",
      "description": "a Linux server with the project's code",
      "use_for": "editing code, builds and tests",
      "claude": ["/home/dev/.local/bin/claude", "--permission-mode", "auto"],
      "workdir": "/home/dev/project",
      "start": ["~/.config/thoughttree/runners/server-start"],
      "connect": ["ssh", "-T", "-o", "BatchMode=yes", "-o", "ControlPath=none", "dev@dev.example.com"]
    }
  },
  "new_idea": { "allowed": ["host", "server"], "default": "host" }
}
```

`new_idea` says which runners a new idea may use. For ideas you already have, allow the runner in their settings.

Before it connects, the app runs the `start` script, which copies the app's own program to the server. Save this as `~/.config/thoughttree/runners/server-start` and make it executable with `chmod +x`:

```sh
#!/bin/sh
# server-start <program> <hash>: put the app's program on the server.
set -eu
host=dev@dev.example.com
dst=.cache/thoughttree/runner-$2
ssh="ssh -o BatchMode=yes -o ControlPath=none"

$ssh $host "test -x $dst" || $ssh $host \
  "mkdir -p .cache/thoughttree && cat > $dst.tmp && chmod +x $dst.tmp && mv $dst.tmp $dst" < "$1"
```

The server needs:

- a login by ssh key, without a password prompt
- Claude Code, logged in, at the path given in `claude`
- `curl`, with which agents send images and files
- the same operating system and processor type as your machine, as it runs the same program

On an ssh runner, agents change files **without any check**, also in auto mode, wherever the login may write. Use a login that can only reach what the agents need.

[docs/runners.md](docs/runners.md) has all options, for example for a sandbox or for a VM that the app starts and stops.

### Know where your data is

Everything is in plain files on your machine:

| Where | What |
|---|---|
| the directory given with `-ideas`, here `~/ideas` | your ideas: memos, messages, images, files and the agents' transcripts, one folder per idea |
| `~/.config/thoughttree` | your runners and their scripts |

Claude Code keeps its own sessions in `~/.claude`, on the machine where the agent ran. Without them your memos are complete, but existing agents can't go on; new ones can.

### Back it up

This packs both directories into one file per day:

```sh
mkdir -p ~/backups
tar -czf ~/backups/thoughttree-$(date +%F).tar.gz -C ~ ideas .config/thoughttree
```

To run it every day at noon, add this line with `crontab -e`. There, `%` needs a backslash:

```
0 12 * * * tar -czf "$HOME/backups/thoughttree-$(date +\%F).tar.gz" -C "$HOME" ideas .config/thoughttree
```

The app may keep running meanwhile. If agents are busy, `tar` may say that a file changed or vanished while it was read; stop the app first if you want an exact copy. Old backups stay until you delete them. Copy them to another disk too, and keep them private: they hold everything you and the agents wrote.

To restore a backup, stop the app, move `~/ideas` out of the way, and unpack the file:

```sh
tar -xzf ~/backups/thoughttree-2027-01-31.tar.gz -C ~
```

## Learn more

- [docs/runners.md](docs/runners.md): all options for runners
- [docs/development.md](docs/development.md): work on thoughttree itself
- [design.md](design.md): how it works inside
