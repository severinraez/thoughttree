package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/store"
)

// Inputs and outputs of the tools. Field descriptions are part of the
// tools' documentation for the agents.

type noInput struct{}

type archivedInput struct {
	Archived bool `json:"archived,omitempty" jsonschema:"also include archived memos and archived links"`
}

type memoRef struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind,omitempty" jsonschema:"handover or notes for an agent memo, the agents' working notes; missing for a normal memo"`
	Title       string    `json:"title"`
	Placeholder bool      `json:"placeholder,omitempty" jsonschema:"the memo is still empty: it stands where the user wants the result of an input; missing for an ordinary memo"`
	Links       []link    `json:"links,omitempty" jsonschema:"linked memos"`
	ArchivedAt  time.Time `json:"archived_at,omitzero" jsonschema:"when the memo was archived; missing if not archived"`
	ArchivedBy  string    `json:"archived_by,omitempty" jsonschema:"who archived the memo: user, or the ID of the control agent that did; missing if not archived"`
}

type link struct {
	ID       string `json:"id" jsonschema:"ID of the linked memo"`
	Archived bool   `json:"archived" jsonschema:"whether the link is archived, because one of the memos is"`
}

type input struct {
	ID     string    `json:"id" jsonschema:"pass it in inputs of spawn_agent or send_to_agent to pass the input on verbatim"`
	Target string    `json:"target,omitempty" jsonschema:"what the input is about within the memo, for example a list item"`
	Text   string    `json:"text"`
	Time   time.Time `json:"time"`
}

type ideaOutput struct {
	Title      string         `json:"title"`
	Inputs     []input        `json:"inputs,omitempty" jsonschema:"the user's inputs on the idea as a whole, oldest first"`
	Memos      []memoRef      `json:"memos" jsonschema:"all memos that are not archived, oldest first, without the agent memos"`
	AgentMemos []agentMemoRef `json:"agent_memos,omitempty" jsonschema:"the agent memos: the agents' working notes, not for the user"`
}

type agentMemoRef struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind" jsonschema:"handover or notes"`
	Title      string    `json:"title"`
	UsedBy     []string  `json:"used_by,omitempty" jsonschema:"IDs of the agents working with it"`
	ArchivedAt time.Time `json:"archived_at,omitzero" jsonschema:"when the memo was archived; missing if not archived"`
}

type memoInput struct {
	MemoID       string `json:"memo_id" jsonschema:"the memo's ID"`
	Archived     bool   `json:"archived,omitempty" jsonschema:"also include archived links"`
	SinceVersion int    `json:"since_version,omitempty" jsonschema:"a version of the memo you have read or written before: title, content, status and questions are then left out if they have not changed since, and only newer inputs are listed"`
	Heading      string `json:"heading,omitempty" jsonschema:"the heading of a chapter, or its slug: content is then only that chapter with its sub-chapters, and questions and inputs are left out"`
	Outline      bool   `json:"outline,omitempty" jsonschema:"list the chapters with their lengths; content is then only the text before the first heading"`
}

type chapterInfo struct {
	Heading    string `json:"heading"`
	Slug       string `json:"slug" jsonschema:"what a link to it has after the #; as heading in get_memo, it tells chapters with the same heading apart"`
	Level      int    `json:"level" jsonschema:"1 to 6; a chapter contains the ones after it that have a higher number"`
	Characters int    `json:"characters" jsonschema:"its length with its sub-chapters"`
}

type memoOutput struct {
	ID          string `json:"id"`
	Kind        string `json:"kind,omitempty" jsonschema:"handover or notes for an agent memo, the agents' working notes; missing for a normal memo"`
	Version     int    `json:"version" jsonschema:"goes up with every change to the memo, including user inputs and links; pass it to update_memo, or as since_version to get_memo"`
	Unchanged   bool   `json:"unchanged,omitempty" jsonschema:"title, content, status and questions have not changed since since_version, and are left out"`
	Title       string `json:"title,omitempty"`
	Placeholder bool   `json:"placeholder,omitempty" jsonschema:"the memo is still empty: it stands where the user wants the result of an input; missing for an ordinary memo"`
	Content     string `json:"content,omitempty" jsonschema:"Markdown; only a part of it with heading or outline"`
	// Its name sorts before content, as the fields are sent in that order:
	// claude shows an agent only the beginning of a very long answer.
	Chapters   []chapterInfo `json:"chapters,omitempty" jsonschema:"the memo's chapters, with outline or if the whole memo is long"`
	Status     string        `json:"status,omitempty" jsonschema:"the memo's status, shown above its content; missing if none"`
	Questions  []string      `json:"questions,omitempty" jsonschema:"questions for the user, each Markdown, shown above the content, numbered from 1 if there is more than one; missing if none"`
	Links      []link        `json:"links,omitempty" jsonschema:"linked memos"`
	Inputs     []input       `json:"inputs,omitempty" jsonschema:"the user's inputs on this memo, oldest first; with since_version only those added since"`
	ArchivedAt time.Time     `json:"archived_at,omitzero" jsonschema:"when the memo was archived; missing if not archived. An archived memo cannot be changed"`
	ArchivedBy string        `json:"archived_by,omitempty" jsonschema:"who archived the memo: user, or the ID of the control agent that did; missing if not archived"`
}

type searchInput struct {
	Query    string `json:"query" jsonschema:"text to look for in titles and contents, case-insensitive"`
	Archived bool   `json:"archived,omitempty" jsonschema:"also include archived memos and archived links"`
}

type searchOutput struct {
	Memos []foundMemo `json:"memos"`
}

type foundMemo struct {
	memoRef
	Matches []match `json:"matches,omitempty" jsonschema:"the first lines that contain the query; missing if only the title does"`
	More    int     `json:"more_matches,omitempty" jsonschema:"how many further lines contain it"`
}

type match struct {
	Heading  string `json:"heading,omitempty" jsonschema:"the chapter the line is in, for get_memo; missing before the first heading"`
	Question bool   `json:"question,omitempty" jsonschema:"the line is in one of the memo's questions, not in its content"`
	Line     string `json:"line" jsonschema:"cut with … if it is long"`
}

type imageInput struct {
	Name string `json:"name" jsonschema:"the image's name: the last part of the URL in its reference, for example 1f3a9c07.png"`
}

type addImageInput struct {
	Path string `json:"path" jsonschema:"the image file's path on the machine you run on, best absolute; ~ and variables are not expanded"`
	Alt  string `json:"alt,omitempty" jsonschema:"the image's alt text, for the reference: what it shows, in a few words"`
}

type addFileInput struct {
	Path string `json:"path" jsonschema:"the file's path on the machine you run on, best absolute; ~ and variables are not expanded"`
}

type uploadOutput struct {
	Command string `json:"command" jsonschema:"run it with Bash, as it is; it prints the Markdown reference to put into a memo"`
}

type getFileInput struct {
	Name   string `json:"name,omitempty" jsonschema:"the file's name: the last part of the URL in its link, for example 1f3a9c07-test.log"`
	MemoID string `json:"memo_id,omitempty" jsonschema:"instead of name: the memo whose text to save as a Markdown file"`
}

type getFileOutput struct {
	Size    int    `json:"size" jsonschema:"in bytes"`
	Version int    `json:"version,omitempty" jsonschema:"the memo's version that you get, for update_memo"`
	Command string `json:"command" jsonschema:"run it with Bash; it saves the file in the temp dir and prints its path. You may change where it is saved"`
}

// change is one of the changes an agent describes to the user.
type change struct {
	Heading string `json:"heading,omitempty" jsonschema:"the heading of the chapter, as it is after the change; leave it out for the whole memo"`
	Note    string `json:"note" jsonschema:"what changed there, in a few words, at most 80 characters, for example 'System is the default; the switch has three choices'"`
}

// report returns r with what a change is for and about.
func report(r app.MemoReport, inputIDs []string, changes []change, minor bool) app.MemoReport {
	r.Inputs, r.Minor = inputIDs, minor
	for _, c := range changes {
		r.Changes = append(r.Changes, app.Change{Heading: c.Heading, Note: c.Note})
	}
	return r
}

type createMemoInput struct {
	Title     string   `json:"title" jsonschema:"short title"`
	Content   string   `json:"content,omitempty" jsonschema:"concise Markdown; leave it out with from_result"`
	Result    string   `json:"from_result,omitempty" jsonschema:"ID of a subagent whose latest result becomes the content, word for word, instead of content: for a result that is in no memo"`
	LinkTo    []string `json:"link_to,omitempty" jsonschema:"IDs of memos to link the new memo to; the first is its parent on the canvas"`
	Status    string   `json:"status,omitempty" jsonschema:"the status of the result it holds, if any: answer, built or waiting for user. The app shows it at the top of the memo"`
	Questions []string `json:"questions,omitempty" jsonschema:"questions the user has to answer, each as an entry of its own: Markdown, without a number, with its options if it has some. The app numbers them and shows them at the top of the memo, each with a button to reply to it. Omit if there are none"`
	InputIDs  []string `json:"input_ids" jsonschema:"IDs of the user's inputs this change is for, from their headers ([input <id> on ...]), also with minor: usually one. The user sees the change with these inputs. An empty list only if it follows from no input, and for an agent memo"`
	Changes   []change `json:"changes,omitempty" jsonschema:"required, unless minor is true or it is an agent memo: what the memo holds, for the user: usually one entry without heading."`
	Minor     bool     `json:"minor,omitempty" jsonschema:"true if the change needs no note for the user: fixing a typo or your own last edit. Otherwise give changes"`
}

type createMemoOutput struct {
	MemoID  string `json:"memo_id,omitempty"`
	Version int    `json:"version,omitempty"`
	Command string `json:"command,omitempty" jsonschema:"with content_file: run it with Bash, as it is; only then is the memo created. It prints the memo's ID and version"`
	Warning string `json:"warning,omitempty" jsonschema:"links in the memo that lead to no heading or memo, for you to fix"`
}

type updateMemoInput struct {
	MemoID    string   `json:"memo_id" jsonschema:"the memo to change"`
	Version   int      `json:"version" jsonschema:"the memo's version your change is based on, as returned by get_memo, create_memo or update_memo"`
	Title     *string  `json:"title,omitempty" jsonschema:"new title; omit to keep it"`
	Content   *string  `json:"content,omitempty" jsonschema:"new Markdown content, replacing the old; omit to keep it"`
	Status    string   `json:"status,omitempty" jsonschema:"the status of the result it holds: answer, built or waiting for user; omit to keep it"`
	Questions []string `json:"questions,omitempty" jsonschema:"questions the user has to answer, each as an entry of its own: Markdown, without a number, with its options if it has some. The app numbers them and shows them at the top of the memo, each with a button to reply to it. The list replaces the memo's questions. Omit it to keep them; give an empty list to remove them once they are answered"`
	InputIDs  []string `json:"input_ids" jsonschema:"IDs of the user's inputs this change is for, from their headers ([input <id> on ...]), also with minor: usually one. The user sees the change with these inputs. An empty list only if it follows from no input, and for an agent memo"`
	Changes   []change `json:"changes,omitempty" jsonschema:"required, unless minor is true or it is an agent memo: what changed, for the user: an entry for each chapter that matters to them, or one without heading for the whole memo."`
	Minor     bool     `json:"minor,omitempty" jsonschema:"true if the change needs no note for the user: fixing a typo or your own last edit. Otherwise give changes"`
}

// The fields with which subagents describe each memo they write, for the
// control agent, are required.
type subagentCreateMemoInput struct {
	Title     string   `json:"title" jsonschema:"short title"`
	Content   string   `json:"content,omitempty" jsonschema:"concise Markdown, without a status line or questions for the user: give those in status and questions"`
	File      string   `json:"content_file,omitempty" jsonschema:"path of a Markdown file on the machine you run on, best absolute, whose text becomes the content, instead of content: for a text that is in a file already, so that you need not type it. You get a command to run"`
	LinkTo    []string `json:"link_to" jsonschema:"IDs of memos to link the new memo to, usually the memo your task concerns; the first is its parent on the canvas"`
	Status    string   `json:"status" jsonschema:"what the memo is now: answer (it answers the task), built (it describes something you built), or waiting for user (the user has to answer or choose before the work goes on, also if the memo lays out options to choose from). The app shows it at the top of the memo. For an agent memo, an empty string"`
	Summary   string   `json:"summary" jsonschema:"two or three sentences for the control agent: what the memo now says, including any decision left to the user. For an agent memo, an empty string"`
	Questions []string `json:"questions,omitempty" jsonschema:"questions the user has to answer, each as an entry of its own: Markdown, without a number, with its options if it has some. The app numbers them and shows them at the top of the memo, each with a button to reply to it. Omit if there are none"`
	Kind      string   `json:"kind,omitempty" jsonschema:"notes for an agent memo: working notes for you and other agents that the user need not review; status and summary are then empty strings, and it takes no questions. Omit for a normal memo"`
	InputIDs  []string `json:"input_ids" jsonschema:"IDs of the user's inputs this change is for, from their headers ([input <id> on ...]), also with minor: usually one, the request you are working on, not those you got as background. The user sees the change with these inputs. An empty list only if you were given no input, and for an agent memo"`
	Changes   []change `json:"changes,omitempty" jsonschema:"required, unless minor is true or it is an agent memo: what the memo holds, for the user: usually one entry without heading."`
	Minor     bool     `json:"minor,omitempty" jsonschema:"true if the change needs no note for the user: fixing a typo or your own last edit. Otherwise give changes"`
}

type subagentUpdateMemoInput struct {
	MemoID    string   `json:"memo_id" jsonschema:"the memo to change"`
	Version   int      `json:"version" jsonschema:"the memo's version your change is based on, as returned by get_memo, create_memo or update_memo"`
	Title     *string  `json:"title,omitempty" jsonschema:"new title; omit to keep it"`
	Content   *string  `json:"content,omitempty" jsonschema:"new Markdown content, replacing the old; omit to keep it"`
	File      string   `json:"content_file,omitempty" jsonschema:"path of a Markdown file on the machine you run on, best absolute, whose text becomes the content, instead of content: for a text that is in a file already, so that you need not type it. You get a command to run"`
	Status    string   `json:"status" jsonschema:"what the memo is now: answer (it answers the task), built (it describes something you built), or waiting for user (the user has to answer or choose before the work goes on, also if the memo lays out options to choose from). The app shows it at the top of the memo. For an agent memo, an empty string"`
	Summary   string   `json:"summary" jsonschema:"two or three sentences for the control agent: what the memo now says, including any decision left to the user. For an agent memo, an empty string"`
	Questions []string `json:"questions,omitempty" jsonschema:"questions the user has to answer, each as an entry of its own: Markdown, without a number, with its options if it has some. The app numbers them and shows them at the top of the memo, each with a button to reply to it. The list replaces the memo's questions. Omit it to keep them; give an empty list to remove them once they are answered"`
	InputIDs  []string `json:"input_ids" jsonschema:"IDs of the user's inputs this change is for, from their headers ([input <id> on ...]), also with minor: usually one, the request you are working on, not those you got as background. The user sees the change with these inputs. An empty list only if you were given no input, and for an agent memo"`
	Changes   []change `json:"changes,omitempty" jsonschema:"required, unless minor is true or it is an agent memo: what changed, for the user: an entry for each chapter that matters to them, or one without heading for the whole memo."`
	Minor     bool     `json:"minor,omitempty" jsonschema:"true if the change needs no note for the user: fixing a typo or your own last edit. Otherwise give changes"`
}

type replacement struct {
	Old string `json:"old" jsonschema:"text in the memo's content, copied exactly, Markdown included; it must occur exactly once, so include enough of its surroundings. Empty appends new at the end"`
	New string `json:"new" jsonschema:"the text to put in its place; empty deletes old"`
	All bool   `json:"replace_all,omitempty" jsonschema:"old may occur more than once; replace every occurrence"`
}

type tableEdit struct {
	Heading     string   `json:"heading,omitempty" jsonschema:"the heading of the chapter the table is in, or its slug; without it, the whole memo is searched"`
	Table       int      `json:"table,omitempty" jsonschema:"which table there, counted from 1, sub-chapters included. Only needed if more than one fits; the error then lists them"`
	Merge       string   `json:"merge,omitempty" jsonschema:"a small Markdown table with only the rows and columns to change. Its first column is the first column of the table and names the rows, ignoring bold, code and links. A column the table lacks is added. A cell you give replaces the old one, an empty one empties it. Example: | Field | Solution |\\n|---|---|\\n| machine_name | Ignore |"`
	AddRows     bool     `json:"add_rows,omitempty" jsonschema:"add rows of merge that the table lacks at its end; without it, they are an error"`
	After       string   `json:"after,omitempty" jsonschema:"the column after which new columns go; without it, at the end"`
	DropRows    []string `json:"drop_rows,omitempty" jsonschema:"rows to remove, by their first cell"`
	DropColumns []string `json:"drop_columns,omitempty" jsonschema:"columns to remove, by their header"`
}

type subagentEditMemoInput struct {
	MemoID    string        `json:"memo_id" jsonschema:"the memo to change"`
	Edits     []replacement `json:"edits,omitempty" jsonschema:"replacements in the memo's content, applied in this order, each to the result of the ones before"`
	Tables    []tableEdit   `json:"tables,omitempty" jsonschema:"changes to tables by the names of their rows and columns, made in this order after edits"`
	Title     *string       `json:"title,omitempty" jsonschema:"new title; omit to keep it"`
	Status    string        `json:"status" jsonschema:"what the memo is now: answer (it answers the task), built (it describes something you built), or waiting for user (the user has to answer or choose before the work goes on, also if the memo lays out options to choose from). The app shows it at the top of the memo. For an agent memo, an empty string"`
	Summary   string        `json:"summary" jsonschema:"two or three sentences for the control agent: what the memo now says, including any decision left to the user. For an agent memo, an empty string"`
	Questions []string      `json:"questions,omitempty" jsonschema:"questions the user has to answer, each as an entry of its own: Markdown, without a number, with its options if it has some. The app numbers them and shows them at the top of the memo, each with a button to reply to it. The list replaces the memo's questions. Omit it to keep them; give an empty list to remove them once they are answered"`
	InputIDs  []string      `json:"input_ids" jsonschema:"IDs of the user's inputs this change is for, from their headers ([input <id> on ...]), also with minor: usually one, the request you are working on, not those you got as background. The user sees the change with these inputs. An empty list only if you were given no input, and for an agent memo"`
	Changes   []change      `json:"changes,omitempty" jsonschema:"required, unless minor is true or it is an agent memo: what changed, for the user: an entry for each chapter that matters to them, or one without heading for the whole memo."`
	Minor     bool          `json:"minor,omitempty" jsonschema:"true if the change needs no note for the user: fixing a typo or your own last edit. Otherwise give changes"`
}

type controlEditMemoInput struct {
	MemoID    string        `json:"memo_id" jsonschema:"the memo to change"`
	Edits     []replacement `json:"edits,omitempty" jsonschema:"replacements in the memo's content, applied in this order, each to the result of the ones before"`
	Tables    []tableEdit   `json:"tables,omitempty" jsonschema:"changes to tables by the names of their rows and columns, made in this order after edits"`
	Title     *string       `json:"title,omitempty" jsonschema:"new title; omit to keep it"`
	Status    string        `json:"status,omitempty" jsonschema:"the status of the result it holds: answer, built or waiting for user; omit to keep it, and for an agent memo"`
	Questions []string      `json:"questions,omitempty" jsonschema:"questions the user has to answer, each as an entry of its own: Markdown, without a number, with its options if it has some. The app numbers them and shows them at the top of the memo, each with a button to reply to it. The list replaces the memo's questions. Omit it to keep them; give an empty list to remove them once they are answered"`
	InputIDs  []string      `json:"input_ids" jsonschema:"IDs of the user's inputs this change is for, from their headers ([input <id> on ...]), also with minor: usually one. The user sees the change with these inputs. An empty list only if it follows from no input, and for an agent memo"`
	Changes   []change      `json:"changes,omitempty" jsonschema:"required, unless minor is true or it is an agent memo: what changed, for the user: an entry for each chapter that matters to them, or one without heading for the whole memo."`
	Minor     bool          `json:"minor,omitempty" jsonschema:"true if the change needs no note for the user: fixing a typo or your own last edit. Otherwise give changes"`
}

type updateMemoOutput struct {
	Version int           `json:"version,omitempty" jsonschema:"the memo's new version"`
	Command string        `json:"command,omitempty" jsonschema:"with content_file: run it with Bash, as it is; only then is the memo changed. It prints the new version"`
	Changed []passage     `json:"changed,omitempty" jsonschema:"edit_memo: the changed passages as they are now, in the memo's order"`
	More    int           `json:"more_changed,omitempty" jsonschema:"how many further passages were changed"`
	Tables  []tableChange `json:"tables,omitempty" jsonschema:"edit_memo: what each entry of tables did"`
	Warning string        `json:"warning,omitempty" jsonschema:"links in the memo that lead to no heading or memo, for you to fix"`
}

type tableChange struct {
	Heading string   `json:"heading,omitempty" jsonschema:"the chapter the table is in"`
	Table   int      `json:"table" jsonschema:"its number among those searched"`
	Columns []string `json:"columns" jsonschema:"its columns now"`
	Rows    int      `json:"rows" jsonschema:"how many rows it has now, without the header"`
	Done    string   `json:"done" jsonschema:"what was changed; check it"`
}

type passage struct {
	Heading string `json:"heading,omitempty" jsonschema:"the chapter it is in; missing before the first heading"`
	Text    string `json:"text" jsonschema:"with a little of what is around it; cut with …"`
}

type linkInput struct {
	A string `json:"a" jsonschema:"ID of one memo"`
	B string `json:"b" jsonschema:"ID of the other memo"`
}

type archiveInput struct {
	MemoIDs []string `json:"memo_ids" jsonschema:"IDs of the memos to archive"`
}

type archiveOutput struct {
	Archived        []string `json:"archived" jsonschema:"the memos archived now"`
	AlreadyArchived []string `json:"already_archived,omitempty" jsonschema:"the memos that were archived before"`
}

type spawnInput struct {
	Task         string   `json:"task" jsonschema:"short label shown in the UI, for example 'balcony alternatives'"`
	Inputs       []string `json:"inputs,omitempty" jsonschema:"IDs of the user's inputs to pass on, from their headers ([input <id> on ...]) or from get_memo and get_idea: the current input, and earlier ones the subagent needs, such as decisions or answers to its questions. The app puts each into the prompt verbatim, with what it was written on; do not repeat their text in the note"`
	Note         string   `json:"note,omitempty" jsonschema:"your text for the subagent, after the inputs: context it cannot find itself and what to return. It does not see your conversation. Without inputs, this is the whole prompt"`
	Tools        []string `json:"tools,omitempty" jsonschema:"built-in tools it may use: WebSearch, WebFetch, Read, Glob, Grep, Write, Edit, Bash"`
	MemoID       string   `json:"memo_id,omitempty" jsonschema:"the memo the task concerns, if any"`
	ResultIn     string   `json:"result_in" jsonschema:"where the result for the user goes: the ID of the memo that will be updated, also of a placeholder; new for a new memo, for which the app creates a placeholder at once; or none if no memo will change, as for a mere merge. If it is a placeholder, the app tells the agent to fill it in. Otherwise, tell the agent in the note"`
	FromHandover string   `json:"from_handover,omitempty" jsonschema:"ID of a handover memo to branch off from: the subagent shares it with the agents working with it, gets a State section in it, and starts with it"`
	AgentMemos   []string `json:"agent_memos,omitempty" jsonschema:"IDs of further agent memos it should work with, such as another agent's notes"`
	Runner       string   `json:"runner,omitempty" jsonschema:"the runner it runs on, which it keeps; see Runners in your prompt"`
	Model        string   `json:"model,omitempty" jsonschema:"the model it uses, which it keeps: the latest version of the one named"`
	Effort       string   `json:"effort,omitempty" jsonschema:"how thoroughly it thinks, from low to max; more takes longer and costs more. Only if the user or the idea's instructions ask for it; without it, the idea's setting applies"`
}

type spawnOutput struct {
	AgentID string `json:"agent_id"`
}

type sendInput struct {
	AgentID  string   `json:"agent_id" jsonschema:"the subagent to continue"`
	Inputs   []string `json:"inputs,omitempty" jsonschema:"IDs of the user's inputs to pass on, from their headers ([input <id> on ...]) or from get_memo and get_idea: the current input, and earlier ones the subagent needs, such as decisions or answers to its questions. The app puts each into the prompt verbatim, with what it was written on; do not repeat their text in the note"`
	Note     string   `json:"note,omitempty" jsonschema:"your text for the subagent, after the inputs: context it cannot find itself and what to return. It does not see your conversation. Without inputs, this is the whole prompt"`
	ResultIn string   `json:"result_in" jsonschema:"where the result for the user goes: the ID of the memo that will be updated, also of a placeholder; new for a new memo, for which the app creates a placeholder at once; or none if no memo will change, as for a mere merge. If it is a placeholder, the app tells the agent to fill it in. Otherwise, tell the agent in the note"`
	Handover bool     `json:"handover,omitempty" jsonschema:"when the user asks for a handover with the request: the subagent first writes its handover for the message, then gets the message in a fresh session"`
	Stop     bool     `json:"stop_running,omitempty" jsonschema:"only when the user asked for it: stop what the agent is running, also in the background, for this message. It can cut off a merge or a release halfway"`
	Effort   string   `json:"effort,omitempty" jsonschema:"how thoroughly the agent thinks from its next turn on, from low to max; more takes longer and costs more. Only if the user or the idea's instructions ask for it; without it, the agent keeps its level. If the agent is working, it may still read this message at its old level"`
}

type agentInput struct {
	AgentID string `json:"agent_id"`
}

type agentInfo struct {
	ID        string   `json:"id"`
	Role      string   `json:"role" jsonschema:"control or subagent"`
	Task      string   `json:"task"`
	Status    string   `json:"status" jsonschema:"running, idle, finished, cancelled, failed or suspended (was not done when the app stopped; the user chooses whether it continues)"`
	MemoID    string   `json:"memo_id,omitempty"`
	Tools     []string `json:"tools,omitzero" jsonschema:"a subagent's built-in tools, as chosen on spawn_agent; every subagent also has thoughttree's memo tools. Empty if it was given none; missing if unknown, and for a control agent"`
	Context   int      `json:"context" jsonschema:"context size in tokens after its last turn"`
	Error     string   `json:"error,omitempty"`
	Runner    string   `json:"runner,omitempty" jsonschema:"the runner it runs on; missing if only host is configured"`
	Model     string   `json:"model" jsonschema:"the model it uses; opus, sonnet and haiku stand for the latest version of each"`
	UsedModel string   `json:"used_model,omitempty" jsonschema:"the exact model that answered its latest step, for example claude-opus-5-6; missing until its first one"`
	Effort    string   `json:"effort" jsonschema:"how thoroughly it thinks, from its next turn on: low, medium, high, xhigh or max"`
	Waiting   bool     `json:"waiting,omitempty" jsonschema:"it is running but waits for its runner to start"`
	Unread    int      `json:"unread_messages,omitempty" jsonschema:"how many of your messages it has not read yet; missing if it has read all"`

	// Only while it is running.
	TurnFor      string        `json:"turn_running_for,omitempty" jsonschema:"how long ago its current turn started, for example 12m30s; missing if it is not running"`
	LastActivity string        `json:"last_activity_ago,omitempty" jsonschema:"how long ago it last did anything: wrote, thought, called a tool or got a result; missing if it is not running"`
	Running      []runningCall `json:"running,omitempty" jsonschema:"the tool calls it waits for and its commands in the background, oldest first; missing if there are none"`
}

type runningCall struct {
	Tool       string `json:"tool,omitempty" jsonschema:"the tool, for example Bash; missing for a background command"`
	Action     string `json:"action" jsonschema:"the command, file or address; for a background command, the agent's description of it"`
	For        string `json:"running_for" jsonschema:"how long it has been running, for example 4m10s"`
	Background bool   `json:"background,omitempty" jsonschema:"it runs in the background: the agent can go on meanwhile"`
}

// describeDelivery tells the control agent what became of its message to agent
// id. stop is whether the message was to stop what the agent is running.
func describeDelivery(id string, d app.Delivery, stop bool) string {
	switch d {
	case app.DeliveryPassed:
		return fmt.Sprintf("Passed on to agent %s, which is working. It reads the message between two steps; until then, list_agents counts it in unread_messages.", id)
	case app.DeliverySoon:
		return fmt.Sprintf("Queued: agent %s is only starting its turn and gets the message as soon as it has started.", id)
	case app.DeliveryAfterHandover:
		return fmt.Sprintf("Queued: agent %s writes its handover first and gets the message after that.", id)
	case app.DeliveryNextTurn:
		s := fmt.Sprintf("Queued, not passed on: the current turn of agent %s takes no more messages. It gets the message in its next turn, once the current one has ended.", id)
		if stop {
			s += " Nothing was stopped. Only cancel_agent can stop it now, which also drops its queued messages, this one too: if the user wants that, send it again afterwards."
		}
		return s
	default:
		return fmt.Sprintf("Passed on to agent %s, which starts on it now.", id)
	}
}

// addDoing puts what a running agent is doing at the time now into info.
func addDoing(info *agentInfo, d app.Doing, now time.Time) {
	ago := func(t time.Time) string { return max(now.Sub(t), 0).Round(time.Second).String() }
	info.TurnFor, info.LastActivity = ago(d.TurnStarted), ago(d.LastActivity)
	for _, c := range d.Running {
		info.Running = append(info.Running, runningCall{Tool: c.Tool, Action: c.Action, For: ago(c.Since), Background: c.Background})
	}
}

type listAgentsOutput struct {
	Agents []agentInfo `json:"agents" jsonschema:"oldest first"`
}

type finishInput struct {
	Summary string `json:"summary" jsonschema:"one line about your handover; if you did not write the handover memo, what your successor needs to know: open questions, agents still working, next steps"`
}

type helperMemo struct {
	MemoID    string `json:"memo_id"`
	Title     string `json:"title"`
	Change    string `json:"change" jsonschema:"created or updated"`
	Status    string `json:"status,omitempty" jsonschema:"the memo's status that the helper gave; missing for an agent memo"`
	Summary   string `json:"summary,omitempty" jsonschema:"the helper's summary of the memo"`
	Questions bool   `json:"questions_for_user,omitempty" jsonschema:"the memo has questions for the user"`
}

type helperChanges struct {
	ID          string       `json:"id"`
	Description string       `json:"description" jsonschema:"what you called it when you started it"`
	Status      string       `json:"status" jsonschema:"running, finished, failed or stopped (before it was done)"`
	Memos       []helperMemo `json:"memos" jsonschema:"the memos it changed; empty if none"`
}

type listHelperChangesOutput struct {
	Helpers []helperChanges `json:"helpers" jsonschema:"oldest first"`
}

func inputs(ins []store.Input) []input {
	out := make([]input, 0, len(ins))
	for _, in := range ins {
		out = append(out, input{ID: in.ID, Target: in.Target, Text: in.Text, Time: in.Time})
	}
	return out
}

// links returns a memo's links, without the archived ones unless archived is
// true.
func links(m store.Memo, archived bool) []link {
	var out []link
	for _, l := range m.Links {
		if archived || !l.Archived {
			out = append(out, link{ID: l.ID, Archived: l.Archived})
		}
	}
	return out
}

func memoRefs(ms []store.Memo, archived bool) []memoRef {
	out := make([]memoRef, 0, len(ms))
	for _, m := range ms {
		out = append(out, memoRef{ID: m.ID, Kind: m.Kind, Title: m.DisplayTitle(), Placeholder: m.Placeholder, Links: links(m, archived), ArchivedAt: m.ArchivedAt, ArchivedBy: m.ArchivedBy})
	}
	return out
}

var readOnly = &mcp.ToolAnnotations{ReadOnlyHint: true}

func ptr[T any](v T) *T { return &v }

func addQueryTools(s *mcp.Server, a *app.App) {
	mcp.AddTool(s, &mcp.Tool{
		Name: app.ToolGetIdea,
		Description: "Get the idea: its title, the user's inputs on the idea as a whole, all memos (ID, title, linked memos), and in their own list the agent memos, the agents' working notes (ID, kind, title, agents working with it). Start here to find your way around; read single memos with get_memo. " +
			"Archived memos are left out, and so are links to them, unless you pass archived: true. Archived memos cannot be changed.",
		Annotations: readOnly,
	}, tool(func(c app.Caller, in archivedInput) (ideaOutput, error) {
		idea, memos, err := a.GetIdea(c, in.Archived)
		if err != nil {
			return ideaOutput{}, err
		}
		users, err := a.AgentMemoUsers(c.IdeaID)
		if err != nil {
			return ideaOutput{}, err
		}
		var normal []store.Memo
		var agentMemos []agentMemoRef
		for _, m := range memos {
			if !m.AgentMemo() {
				normal = append(normal, m)
				continue
			}
			agentMemos = append(agentMemos, agentMemoRef{ID: m.ID, Kind: m.Kind, Title: m.DisplayTitle(), UsedBy: users[m.ID], ArchivedAt: m.ArchivedAt})
		}
		return ideaOutput{Title: idea.Title, Inputs: inputs(idea.Inputs), Memos: memoRefs(normal, in.Archived), AgentMemos: agentMemos}, nil
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name: app.ToolGetMemo,
		Description: "Get one memo: version, title, Markdown content, status, questions for the user, linked memos, and the user's inputs on it. " +
			"To look again at a memo you have read or written before, pass its version then as since_version: if title, content, status and questions are unchanged, they are left out (unchanged: true), and only newer inputs are listed. " +
			"To save reading a long memo, pass outline: true for its status, questions, inputs, chapters and the text before the first heading, and then heading for one chapter. " +
			"It returns archived memos too, with archived_at set; they cannot be changed. Archived links are left out unless you pass archived: true.",
		Annotations: readOnly,
	}, tool(func(c app.Caller, in memoInput) (memoOutput, error) {
		m, err := a.OpenMemo(c, in.MemoID)
		if err != nil {
			return memoOutput{}, err
		}
		return readMemo(m, in)
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name: app.ToolSearchMemos,
		Description: "Find memos whose title or content contains the query (case-insensitive substring). Returns ID and title of each match, and the lines that contain the query with the chapters they are in. " +
			"Archived memos are left out, and so are links to them, unless you pass archived: true. Archived memos cannot be changed.",
		Annotations: readOnly,
	}, tool(func(c app.Caller, in searchInput) (searchOutput, error) {
		ms, err := a.SearchMemos(c, in.Query, in.Archived)
		if err != nil {
			return searchOutput{}, err
		}
		out := searchOutput{Memos: []foundMemo{}}
		for i, ref := range memoRefs(ms, in.Archived) {
			f := foundMemo{memoRef: ref}
			f.Matches, f.More = matches(ms[i], in.Query)
			out.Memos = append(out.Memos, f)
		}
		return out, nil
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolGetImage,
		Description: "See an image of the idea. Inputs, memos and prompts refer to images in Markdown, as ![alt](/ideas/<idea>/images/<name>).",
		Annotations: readOnly,
	}, func(_ context.Context, req *mcp.CallToolRequest, in imageInput) (*mcp.CallToolResult, any, error) {
		c, err := caller(req)
		if err != nil {
			return nil, nil, err
		}
		img, err := a.GetImage(c, path.Base(in.Name)) // the whole URL works too
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, fmt.Errorf("this idea has no image %q: give the name from a reference, so for ![alt](/ideas/<idea>/images/<name>) the part <name>", in.Name)
		}
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: img.Data, MIMEType: img.Type}}}, nil, nil
	})
}

// memoView is what get_memo returns of m. With since > 0, it leaves out
// what has not changed since that version. A memo whose ContentVersion is
// unknown counts as changed, and an input whose Version is unknown as older:
// the user's inputs reach the agent they are for in its prompt anyway.
func memoView(m store.Memo, since int, archived bool) memoOutput {
	out := memoOutput{ID: m.ID, Kind: m.Kind, Placeholder: m.Placeholder, Version: m.Version, Links: links(m, archived), ArchivedAt: m.ArchivedAt, ArchivedBy: m.ArchivedBy}
	ins := m.Inputs
	if since > 0 {
		ins = slices.DeleteFunc(slices.Clone(ins), func(in store.Input) bool { return in.Version <= since })
	}
	out.Inputs = inputs(ins)
	if since > 0 && m.ContentVersion > 0 && m.ContentVersion <= since {
		out.Unchanged = true
		return out
	}
	out.Title, out.Content, out.Status, out.Questions = m.DisplayTitle(), m.Content, m.Status, m.Questions
	return out
}

// Descriptions of the memo tools, shared by both roles.
const (
	createMemoDoc = "Create a memo in the idea and show it to the user. Content is concise Markdown. " +
		"Pass link_to to link it to the memos it grew from; the first one is its parent, and the new memo is placed below it. Returns the new memo's ID and version."
	updateMemoDoc = "Change a memo's title and/or content. Not for a change within a table, such as a new column or new rows, even if it touches every row: use edit_memo with tables for that. The content replaces the old content as a whole, so read the memo first with get_memo when you extend it. " +
		"Pass the version your change is based on. The update is refused if the memo has changed since, for example because the user wrote to it: " +
		"then read it again, reconcile your change with what is new, and retry with the new version. Archived memos cannot be changed."
	editMemoDoc = "Change parts of a memo: replace text in its content, and change its title, status or questions. Prefer it to update_memo unless you rewrite most of the memo, since you send only what changes. " +
		"Each edit replaces old, copied exactly from the content, by new; old must occur exactly once, unless you set replace_all. No version is needed: the edits apply to the memo as it is now, " +
		"so a change the user made in between only gets in the way if it touched the text you replace. If an edit does not fit, nothing is changed and the error says which one; read the memo again and retry. " +
		"For a table, use tables instead of edits: it finds rows and columns by name, so you can add a column, fill in cells, and add or remove rows without copying the rest. " +
		"Archived memos cannot be changed. Returns the memo's new version and the changed passages, so you need not read the memo again to check them."
	createFileDoc = " For a text that is in a file already, or that you made with a script, give content_file instead of content: you get a curl command that sends the file, and running it with Bash creates the memo."
	updateFileDoc = " With content_file instead of content, the new text comes from a file, and running the returned curl command with Bash makes the change. To change a long memo with a script or an editor, save its text with get_file (memo_id), change the file and send it back with the version you got. " +
		"New inputs and links since then do no harm with content_file; if the text, title, status or questions have changed, nothing is saved, and you still have your file."
	reportDoc = " Also say what the memo is now (status, summary, questions_for_user): the control agent gets this instead of the memo when your turn ends. " +
		"If you change a memo several times, the last call counts. For an agent memo, give empty strings and no questions."
	changeDoc = " Name the user's inputs the change is for in input_ids, and say in changes, in a few words, what changed in which chapter: the user sees this with their input, as the reply to it. " +
		"For a change that needs no note, such as fixing a typo, set minor instead of changes. A call with neither is refused, except for an agent memo. A later note on the same chapter in the same turn replaces the earlier one."
	agentMemoDoc = " With kind notes, it creates an agent memo instead: working notes for you and other agents, which the user need not review; give status and summary as empty strings and no questions then."
)

// createFromFile returns the command that creates a memo with the text of file.
func createFromFile(a *app.App, c app.Caller, title, content, file, kind string, linkTo []string, r app.MemoReport) (createMemoOutput, error) {
	if content != "" {
		return createMemoOutput{}, errors.New("give either content or content_file, not both. Nothing was created")
	}
	cmd, err := a.CreateMemoCommand(c, title, file, kind, linkTo, r)
	return createMemoOutput{Command: cmd}, err
}

// updateFromFile returns the command that replaces a memo's text by that of
// file.
func updateFromFile(a *app.App, c app.Caller, id string, version int, title, content *string, file string, r app.MemoReport) (updateMemoOutput, error) {
	if content != nil {
		return updateMemoOutput{}, errors.New("give either content or content_file, not both. Nothing was changed")
	}
	cmd, err := a.UpdateMemoCommand(c, id, version, title, file, r)
	return updateMemoOutput{Command: cmd}, err
}

// updateMemo checks and makes a change to a memo, for either role.
func updateMemo(a *app.App, c app.Caller, id string, version int, title, content *string, r app.MemoReport) (updateMemoOutput, error) {
	if title == nil && content == nil {
		return updateMemoOutput{}, fmt.Errorf("nothing to change: give title or content")
	}
	m, err := a.UpdateMemo(c, id, version, title, content, r)
	if errors.Is(err, store.ErrConflict) {
		return updateMemoOutput{}, fmt.Errorf("%w. Nothing was changed. The memo has changed since you read it: read it again with get_memo, reconcile your change with what is new, and call update_memo with the new version", err)
	}
	if err != nil {
		return updateMemoOutput{}, err
	}
	return updateMemoOutput{Version: m.Version, Warning: a.LinkWarning(c, m)}, nil
}

// editMemo makes the replacements in a memo, for any role.
func editMemo(a *app.App, c app.Caller, id string, title *string, edits []replacement, tables []tableEdit, r app.MemoReport) (updateMemoOutput, error) {
	rs := make([]app.Replacement, 0, len(edits))
	for _, e := range edits {
		rs = append(rs, app.Replacement{Old: e.Old, New: e.New, All: e.All})
	}
	ts := make([]app.TableEdit, 0, len(tables))
	for _, t := range tables {
		ts = append(ts, app.TableEdit(t))
	}
	done, err := a.EditMemoParts(c, id, app.MemoEdit{Title: title, Edits: rs, Tables: ts}, r)
	if err != nil {
		return updateMemoOutput{}, err
	}
	out := updateMemoOutput{Version: done.Memo.Version, More: done.More, Warning: a.LinkWarning(c, done.Memo)}
	for _, t := range done.Tables {
		out.Tables = append(out.Tables, tableChange(t))
	}
	for _, p := range done.Changed {
		out.Changed = append(out.Changed, passage{Heading: p.Heading, Text: p.Text})
	}
	return out, nil
}

// errNoContent is returned for a new memo without a text.
var errNoContent = errors.New("give content or content_file. Nothing was created")

// addSubagentTools adds the tools with which a subagent writes its results
// into memos. They are the control agent's memo tools, with a report of each
// change for the control agent.
func addSubagentTools(s *mcp.Server, a *app.App) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolCreateMemo,
		Description: createMemoDoc + createFileDoc + changeDoc + reportDoc + agentMemoDoc,
	}, tool(func(c app.Caller, in subagentCreateMemoInput) (createMemoOutput, error) {
		r := report(app.MemoReport{Status: in.Status, Summary: in.Summary, Questions: in.Questions}, in.InputIDs, in.Changes, in.Minor)
		if in.File != "" {
			return createFromFile(a, c, in.Title, in.Content, in.File, in.Kind, in.LinkTo, r)
		}
		if in.Content == "" {
			return createMemoOutput{}, errNoContent
		}
		m, err := a.CreateMemoOfKind(c, in.Title, in.Content, in.Kind, in.LinkTo, r)
		if err != nil {
			return createMemoOutput{}, err
		}
		return createMemoOutput{MemoID: m.ID, Version: m.Version, Warning: a.LinkWarning(c, m)}, nil
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolLinkMemos,
		Description: "Link an agent memo you work with, or the memo that the app told you to fill in, to another memo, for example your notes memo to the memo they concern. Links have no direction; linking twice does nothing. Archived memos cannot be linked.",
		Annotations: &mcp.ToolAnnotations{IdempotentHint: true},
	}, okTool(func(c app.Caller, in linkInput) (string, error) {
		if err := a.LinkMemos(c, in.A, in.B); err != nil {
			return "", err
		}
		return "ok", nil
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolUpdateMemo,
		Description: updateMemoDoc + updateFileDoc + changeDoc + reportDoc,
	}, tool(func(c app.Caller, in subagentUpdateMemoInput) (updateMemoOutput, error) {
		r := report(app.MemoReport{Status: in.Status, Summary: in.Summary, Questions: in.Questions}, in.InputIDs, in.Changes, in.Minor)
		if in.File != "" {
			return updateFromFile(a, c, in.MemoID, in.Version, in.Title, in.Content, in.File, r)
		}
		return updateMemo(a, c, in.MemoID, in.Version, in.Title, in.Content, r)
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolEditMemo,
		Description: editMemoDoc + changeDoc + reportDoc,
	}, tool(func(c app.Caller, in subagentEditMemoInput) (updateMemoOutput, error) {
		r := report(app.MemoReport{Status: in.Status, Summary: in.Summary, Questions: in.Questions}, in.InputIDs, in.Changes, in.Minor)
		return editMemo(a, c, in.MemoID, in.Title, in.Edits, in.Tables, r)
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name: app.ToolListHelperChanges,
		Description: "List your helpers, those you started with the Agent tool and those a skill started, with the memos each of them created or changed: ID, title, status, the helper's summary and whether the memo has questions for the user. " +
			"The app records this itself, so it is complete even if a helper was stopped or did not report a change.",
		Annotations: readOnly,
	}, tool(func(c app.Caller, _ noInput) (listHelperChangesOutput, error) {
		hs, err := a.ListHelperChanges(c)
		if err != nil {
			return listHelperChangesOutput{}, err
		}
		out := listHelperChangesOutput{Helpers: make([]helperChanges, 0, len(hs))}
		for _, h := range hs {
			hc := helperChanges{ID: h.ID, Description: h.Task, Status: h.Status, Memos: []helperMemo{}}
			for _, ch := range h.Changes {
				change := "updated"
				if ch.Created {
					change = "created"
				}
				hc.Memos = append(hc.Memos, helperMemo{MemoID: ch.MemoID, Title: ch.Title, Change: change, Status: ch.Status, Summary: ch.Summary, Questions: ch.QuestionsForUser})
			}
			out.Helpers = append(out.Helpers, hc)
		}
		return out, nil
	}))

	addFileTools(s, a)
}

// addFileTools adds the tools that move images and files between the machine
// an agent runs on and the idea.
func addFileTools(s *mcp.Server, a *app.App) {
	mcp.AddTool(s, &mcp.Tool{
		Name: app.ToolAddImage,
		Description: "Add an image file to the idea, to show it in a memo: a screenshot, mockup or diagram you made. PNG, JPEG, GIF or WebP, at most 5 MB. " +
			"Returns a curl command that uploads the file; run it with Bash. " +
			"It prints a Markdown reference, ![alt](/ideas/<idea>/images/<name>), to put into a memo with create_memo, edit_memo or update_memo. " +
			"Adding the image alone shows it nowhere." + transferDoc,
	}, tool(func(c app.Caller, in addImageInput) (uploadOutput, error) {
		cmd, err := a.UploadCommand(c, in.Path, true, in.Alt)
		return uploadOutput{Command: cmd}, err
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name: app.ToolAddFile,
		Description: "Attach a file to the idea, to link it in a memo: a log, test output, data or any other file, at most 20 MB. You need not read it. " +
			"Returns a curl command that uploads the file; run it with Bash. " +
			"It prints a Markdown link, [test.log](/ideas/<idea>/files/<name>), to put into a memo with create_memo, edit_memo or update_memo. " +
			"For an image to show in a memo, use add_image." + transferDoc,
	}, tool(func(c app.Caller, in addFileInput) (uploadOutput, error) {
		cmd, err := a.UploadCommand(c, in.Path, false, "")
		return uploadOutput{Command: cmd}, err
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name: app.ToolGetFile,
		Description: "Download a file that a memo or a user input links to as [test.log](/ideas/<idea>/files/<name>). " +
			"Returns the file's size and a curl command that saves it on the machine you run on; run it with Bash. " +
			"Then search the file with Grep or read only the parts you need. " +
			"With memo_id instead of name, you get a memo's text as a Markdown file and its version, for example to compare it with diff, or to change it and send it back with content_file of update_memo." + transferDoc,
		Annotations: readOnly,
	}, tool(func(c app.Caller, in getFileInput) (getFileOutput, error) {
		if (in.Name == "") == (in.MemoID == "") {
			return getFileOutput{}, errors.New("give either name or memo_id")
		}
		if in.MemoID != "" {
			m, cmd, err := a.MemoDownloadCommand(c, in.MemoID)
			return getFileOutput{Size: len(m.Content), Version: m.Version, Command: cmd}, err
		}
		size, cmd, err := a.DownloadCommand(c, path.Base(in.Name)) // the whole URL works too
		if errors.Is(err, store.ErrNotFound) {
			return getFileOutput{}, fmt.Errorf("this idea has no file %q: give the name from a link, so for [test.log](/ideas/<idea>/files/<name>) the part <name>. For images, use get_image. If the name is right, the user has deleted the file", in.Name)
		}
		return getFileOutput{Size: size, Command: cmd}, err
	}))
}

// transferDoc is the part of their descriptions that the file tools share.
const transferDoc = " The command's URL works once, within 10 minutes."

func addControlTools(s *mcp.Server, a *app.App) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolCreateMemo,
		Description: createMemoDoc + changeDoc,
	}, tool(func(c app.Caller, in createMemoInput) (createMemoOutput, error) {
		r := report(app.MemoReport{Status: in.Status, Questions: in.Questions}, in.InputIDs, in.Changes, in.Minor)
		var m store.Memo
		var err error
		switch {
		case in.Result != "" && in.Content != "":
			err = errors.New("give either content or from_result, not both. Nothing was created")
		case in.Result != "":
			m, err = a.CreateMemoFromResult(c, in.Title, in.Result, in.LinkTo, r)
		case in.Content == "":
			err = errors.New("give content, or from_result to use a subagent's result. Nothing was created")
		default:
			m, err = a.CreateMemo(c, in.Title, in.Content, in.LinkTo, r)
		}
		if err != nil {
			return createMemoOutput{}, err
		}
		return createMemoOutput{MemoID: m.ID, Version: m.Version, Warning: a.LinkWarning(c, m)}, nil
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolUpdateMemo,
		Description: updateMemoDoc + changeDoc,
	}, tool(func(c app.Caller, in updateMemoInput) (updateMemoOutput, error) {
		return updateMemo(a, c, in.MemoID, in.Version, in.Title, in.Content, report(app.MemoReport{Status: in.Status, Questions: in.Questions}, in.InputIDs, in.Changes, in.Minor))
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolEditMemo,
		Description: editMemoDoc + changeDoc,
	}, tool(func(c app.Caller, in controlEditMemoInput) (updateMemoOutput, error) {
		return editMemo(a, c, in.MemoID, in.Title, in.Edits, in.Tables, report(app.MemoReport{Status: in.Status, Questions: in.Questions}, in.InputIDs, in.Changes, in.Minor))
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolLinkMemos,
		Description: "Link two memos, for example a list and the memo that details one of its items. Links have no direction; linking twice does nothing. Archived memos cannot be linked.",
		Annotations: &mcp.ToolAnnotations{IdempotentHint: true},
	}, okTool(func(c app.Caller, in linkInput) (string, error) {
		if err := a.LinkMemos(c, in.A, in.B); err != nil {
			return "", err
		}
		return "ok", nil
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name: "archive_memos",
		Description: "Archive memos, when the user asked for it. An archived memo leaves the canvas, can no longer be changed, linked to or worked on, and the questions in it are hidden from the user. Agents cannot undo it; only the user can restore an archived memo. " +
			"Its links are marked archived, which raises the versions of the memos linked to it. " +
			"If an ID is unknown, nothing is archived. Memos that were archived already are listed as already_archived; that is no error.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true), IdempotentHint: true},
	}, tool(func(c app.Caller, in archiveInput) (archiveOutput, error) {
		archived, already, err := a.ArchiveMemos(c, in.MemoIDs)
		if err != nil {
			return archiveOutput{}, err
		}
		if archived == nil {
			archived = []string{}
		}
		return archiveOutput{Archived: archived, AlreadyArchived: already}, nil
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name:        "send_to_agent",
		InputSchema: sendSchema,
		Description: "Continue an existing subagent's session with a new message, for a follow-up that needs the context it already has. " +
			"The message is the user's inputs you name in inputs, verbatim, followed by your note. Give at least one of the two. " +
			"Returns at once and says whether the message was passed on or has to wait; the answer arrives later as a separate message. " +
			"An agent that is working reads the message during its turn, between two steps; a running command that keeps it from that for more than a few seconds is moved to the background and goes on there. It then gives one result for all its messages. " +
			"If the agent is handing over, the message waits until that is done. " +
			"With stop_running: true, the agent's running command and its background commands are stopped, and it gets the message at once. Only when the user asked for that. " +
			"With handover: true, the agent first writes its handover memo for the message and then gets it in a fresh session.",
	}, okTool(func(c app.Caller, in sendInput) (string, error) {
		if in.Stop && in.Handover {
			return "", errors.New("give either handover or stop_running, not both")
		}
		d, err := a.Send(c, in.AgentID, app.Send{Inputs: in.Inputs, Note: in.Note, Handover: in.Handover, Stop: in.Stop, Effort: in.Effort, ResultIn: in.ResultIn})
		if err != nil {
			return "", err
		}
		return describeDelivery(in.AgentID, d, in.Stop) + " Its answer will reach you as a message.", nil
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name: "list_agents",
		Description: "List the idea's agents, including yourself and earlier control agents: ID, role, task, status, the memo it concerns, and context size. For a subagent also its built-in tools, which it keeps: check them before you give it a follow-up, for example whether it can edit files. " +
			"For a running agent also how long its turn has taken, how long ago it last did anything, and which commands it is running. An agent that has done nothing for long while a command runs is waiting for that command; one with nothing running may be stuck. unread_messages counts your messages that a subagent has not read yet.",
		Annotations: readOnly,
	}, tool(func(c app.Caller, _ noInput) (listAgentsOutput, error) {
		recs, err := a.ListAgents(c)
		if err != nil {
			return listAgentsOutput{}, err
		}
		doing, now := a.Doing(c), time.Now()
		out := listAgentsOutput{Agents: make([]agentInfo, 0, len(recs))}
		for _, r := range recs {
			info := agentInfo{ID: r.ID, Role: r.Role, Task: r.Task, Status: r.Status, MemoID: r.MemoID, Context: r.Context, Error: r.Error, Waiting: r.Waiting, Model: r.Model, UsedModel: r.UsedModel, Effort: r.EffortLevel()}
			if a.MultiRunner() {
				info.Runner = store.RunnerOrHost(r.Runner)
			}
			if r.Role == store.RoleSubagent {
				info.Tools = r.Tools
				info.Unread = r.Unread()
			}
			if d, ok := doing[r.ID]; ok {
				addDoing(&info, d, now)
			}
			out.Agents = append(out.Agents, info)
		}
		return out, nil
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name: "cancel_agent",
		Description: "Stop a running subagent: interrupts its current turn and drops its queued messages. Its session stays, so send_to_agent can continue it later. " +
			"Returns the memos it changed in the turn, which may be half done; no further message about the turn will come.",
	}, okTool(func(c app.Caller, in agentInput) (string, error) {
		changes, err := a.CancelSubagent(c, in.AgentID)
		if err != nil {
			return "", err
		}
		return "cancelled.\n" + app.DescribeChanges(changes), nil
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name: "finish_work",
		Description: "Hand over to a new control agent. Call this when the app asks you to hand over, once you have written your handover into the handover memo it names. " +
			"The summary is a fallback: if you did not change the handover memo, it goes into your State section there. " +
			"The idea itself is stored, so do not repeat its contents. After this call, end your turn.",
	}, okTool(func(c app.Caller, in finishInput) (string, error) {
		if err := a.FinishWork(c, in.Summary); err != nil {
			return "", err
		}
		return "ok; a new control agent takes over with your summary", nil
	}))
}

// spawnSchema is spawn_agent's input schema, inferred from spawnInput.
var spawnSchema = func() *jsonschema.Schema {
	s, err := jsonschema.For[spawnInput](nil)
	if err != nil {
		panic(err)
	}
	for _, m := range app.SubagentModels {
		s.Properties["model"].Enum = append(s.Properties["model"].Enum, m)
	}
	addEffortLevels(s)
	return s
}()

// sendSchema is send_to_agent's input schema, inferred from sendInput.
var sendSchema = func() *jsonschema.Schema {
	s, err := jsonschema.For[sendInput](nil)
	if err != nil {
		panic(err)
	}
	addEffortLevels(s)
	return s
}()

// addEffortLevels makes the property effort of s an enum of the levels. The
// idea's own level is not named: a control agent whose tools differ from
// those it started with hands over, which a changed setting should not cause.
func addEffortLevels(s *jsonschema.Schema) {
	for _, l := range agents.EffortLevels {
		s.Properties["effort"].Enum = append(s.Properties["effort"].Enum, l)
	}
}

// addSpawnTool adds spawn_agent to a control agent's server, or replaces it.
// Its runner parameter is an enum of the allowed runners, with the default;
// without allowed runners (only host configured), it has none.
func addSpawnTool(s *mcp.Server, a *app.App, allowed []string, def string) {
	schema := spawnSchema.CloneSchemas()
	schema.Properties["model"].Description += "; default " + a.DefaultModel()
	runnerDoc := ""
	if len(allowed) == 0 {
		delete(schema.Properties, "runner")
	} else {
		r := schema.Properties["runner"]
		r.Enum = nil
		for _, n := range allowed {
			r.Enum = append(r.Enum, n)
		}
		runnerDoc = " Pass runner to choose where it runs, among the runners this idea allows"
		if def != "" {
			r.Description += "; default " + def
			runnerDoc += "; without it, it runs on " + def
		}
		runnerDoc += ". An agent keeps its runner."
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "spawn_agent",
		InputSchema: schema,
		Description: "Delegate a piece of work to a new subagent. This is the only way to get research or other work done. " +
			"The subagent runs in its own session; it sees only its prompt and can read the idea with get_idea, get_memo, search_memos and get_image, and, if it has Bash, add images and files of its own to memos and download files from them. " +
			"Its prompt is the user's inputs you name in inputs, verbatim, followed by your note. Give at least one of the two. " +
			"It writes its result into memos itself, with create_memo, edit_memo and update_memo; pass memo_id so that it knows which memo the task concerns. " +
			"If the task is about an image that is not in one of the inputs, put its Markdown reference into the note. " +
			"Give it the built-in tools it needs (for research usually WebSearch and WebFetch). " +
			"To have it continue or build on another agent's work, pass from_handover (it then shares that agent's handover memo) and agent_memos. " +
			"Returns the agent ID at once; the subagent's result arrives later as a separate message, with the memos it changed, so end your turn instead of waiting. " +
			"Refused when too many subagents are running: then wait for results or reuse an agent with send_to_agent." + runnerDoc,
	}, tool(func(c app.Caller, in spawnInput) (spawnOutput, error) {
		id, err := a.SpawnAgent(c, app.Spawn{Task: in.Task, Inputs: in.Inputs, Note: in.Note, Tools: in.Tools, MemoID: in.MemoID, ResultIn: in.ResultIn, FromHandover: in.FromHandover, AgentMemos: in.AgentMemos, Runner: in.Runner, Model: in.Model, Effort: in.Effort})
		if err != nil {
			return spawnOutput{}, err
		}
		return spawnOutput{AgentID: id}, nil
	}))

}
