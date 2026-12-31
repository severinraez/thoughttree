package app

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// Agents move files between the machine they run on and the idea with curl, so
// that the contents never pass through their context and the app opens no
// files for them. A tool call makes a transfer: a one-time code in a URL below
// the MCP server's, and the command that uses it. The URL starts with the
// address the agent has for the MCP server, so it is right wherever the
// agent's tools work.

// transferTTL is how long a transfer can be started.
const transferTTL = 10 * time.Minute

// ErrNoTransfer is returned for a code that is unknown, used or expired.
var ErrNoTransfer = errors.New("this URL is not valid (any more): each works once, for 10 minutes. Call the tool again for a new one")

// Transfer is one upload or download of a file by an agent.
type Transfer struct {
	Upload bool

	ideaID string
	name   string // upload: the file's name; download: the name it is stored under
	image  bool   // upload: an image, to be shown in a memo
	alt    string // upload: the image's alt text
	// save makes an uploaded text a memo's, and returns what to tell the agent;
	// nil for a file or image.
	save    func(data []byte) (string, error)
	text    []byte // download: what to send instead of a stored file
	expires time.Time
}

// ForMemo reports whether the upload becomes a memo's text.
func (t Transfer) ForMemo() bool { return t.save != nil }

// MaxSize is how many bytes an upload may have.
func (t Transfer) MaxSize() int64 {
	switch {
	case t.save != nil:
		return maxMemoFile
	case t.image:
		return store.MaxImageSize
	}
	return store.MaxFileSize
}

// transfers holds the transfers not yet used, by code. The zero value is ready
// for use.
type transfers struct {
	mu     sync.Mutex
	byCode map[string]Transfer
}

func (ts *transfers) add(code string, t Transfer) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.byCode == nil {
		ts.byCode = map[string]Transfer{}
	}
	now := time.Now()
	for c, old := range ts.byCode {
		if now.After(old.expires) {
			delete(ts.byCode, c)
		}
	}
	ts.byCode[code] = t
}

// take returns the transfer with the code and direction and removes it, so
// that nobody else can use it.
func (ts *transfers) take(code string, upload bool) (Transfer, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	t, ok := ts.byCode[code]
	if !ok || t.Upload != upload || time.Now().After(t.expires) {
		return Transfer{}, ErrNoTransfer
	}
	delete(ts.byCode, code)
	return t, nil
}

// UploadCommand returns the shell command with which a subagent sends the file
// at path, on the machine it runs on, to the app. The command prints the
// Markdown reference to the file. An image is stored as one, to be shown in
// memos with the alt text.
func (a *App) UploadCommand(c Caller, file string, image bool, alt string) (string, error) {
	return a.upload(c, file, Transfer{name: path.Base(file), image: image, alt: alt})
}

// upload returns the shell command that sends the file at path to t.
func (a *App) upload(c Caller, file string, t Transfer) (string, error) {
	switch {
	case file == "":
		return "", errors.New("no path given")
	case strings.HasPrefix(file, "~"), strings.HasPrefix(file, "$"):
		return "", fmt.Errorf("path %q: ~ and variables are not expanded; give the full path", file)
	case strings.ContainsFunc(file, func(r rune) bool { return r < ' ' || r == 0x7f }):
		return "", errors.New("the path has control characters; rename the file first")
	}
	t.Upload = true
	url, err := a.newTransfer(c, t)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(file) {
		file = "./" + file // curl reads stdin for "-" and "."
	}
	// -g, or curl would take {} and [] in the path as patterns.
	// --fail-with-body, so that the agent sees why the app refused the file.
	return fmt.Sprintf("curl -gsS --fail-with-body --noproxy '*' -T %s %s", shellQuote(file), url), nil
}

// DownloadCommand returns the size in bytes of a file of the caller's idea,
// and the shell command with which a subagent downloads it to its temp dir.
// The command prints the path it saved the file to.
func (a *App) DownloadCommand(c Caller, name string) (size int, command string, err error) {
	data, err := a.st.File(c.IdeaID, name)
	if err != nil {
		return 0, "", err
	}
	command, err = a.download(c, Transfer{name: name})
	return len(data), command, err
}

// download returns the shell command that saves what t sends to the agent's
// temp dir, under t's name, and prints the path. The name must be safe in a
// command; the store allows no special characters.
func (a *App) download(c Caller, t Transfer) (string, error) {
	url, err := a.newTransfer(c, t)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`curl -fsS --noproxy '*' -w '%%{filename_effective}\n' -o "${TMPDIR:-/tmp}/%s" %s`, t.name, url), nil
}

// newTransfer registers t for the caller and returns its URL.
func (a *App) newTransfer(c Caller, t Transfer) (url string, err error) {
	mcpURL := a.opts.MCPURL
	switch c.Role {
	case store.RoleCLI: // it runs on this machine, with whatever tools the user gave it
	case store.RoleSubagent:
		a.mu.Lock()
		ag, err := a.lookupLocked(c.IdeaID, c.AgentID)
		if err != nil {
			a.mu.Unlock()
			return "", err
		}
		rec := ag.rec
		a.mu.Unlock()
		// Nil means that the tools are unknown.
		if rec.Tools != nil && !slices.Contains(rec.Tools, "Bash") {
			return "", errors.New("this takes a curl command, and you were not given the Bash tool. Say so in your result, so that an agent with Bash can do it")
		}
		mcpURL = a.agentMCPURL(rec)
	default:
		return "", errors.New("only subagents may move files")
	}
	t.ideaID, t.expires = c.IdeaID, time.Now().Add(transferTTL)
	code := rand.Text()
	a.transfers.add(code, t)
	return mcpURL + "/files/" + code, nil
}

// StartTransfer returns the transfer with the code, which nobody can start
// again. The caller ends it with FinishUpload or ReadDownload, and gives it
// back with RetryTransfer if it failed.
func (a *App) StartTransfer(code string, upload bool) (Transfer, error) {
	return a.transfers.take(code, upload)
}

// RetryTransfer lets a transfer that failed be started again with its code,
// until it expires.
func (a *App) RetryTransfer(code string, t Transfer) { a.transfers.add(code, t) }

// FinishUpload stores the uploaded file and returns the Markdown reference to
// it, or makes it a memo's text and returns what became of the memo.
func (a *App) FinishUpload(t Transfer, data []byte) (answer string, err error) {
	if t.save != nil {
		return t.save(data)
	}
	if t.image {
		name, err := a.st.AddImage(t.ideaID, data)
		if err != nil {
			return "", err
		}
		alt := strings.NewReplacer("[", "", "]", "", "\n", " ").Replace(t.alt)
		return fmt.Sprintf("![%s](%s)", alt, imageURL(t.ideaID, name)), nil
	}
	name, err := a.st.AddFile(t.ideaID, t.name, data)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("[%s](%s)", store.CleanFileName(t.name), fileURL(t.ideaID, name)), nil
}

// ReadDownload returns the contents of the file to download.
func (a *App) ReadDownload(t Transfer) ([]byte, error) {
	if t.text != nil {
		return t.text, nil
	}
	return a.st.File(t.ideaID, t.name)
}

// File returns the contents of a file of the idea.
func (a *App) File(ideaID, name string) ([]byte, error) { return a.st.File(ideaID, name) }

// FileInfo returns the size and the start of a file of the idea.
func (a *App) FileInfo(ideaID, name string) (store.FileInfo, error) {
	return a.st.FileInfo(ideaID, name)
}

// shellQuote returns s as one word for a POSIX shell.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// fileURL returns where the web UI serves a file. Memos and inputs refer to
// files by this URL.
func fileURL(ideaID, name string) string {
	return fmt.Sprintf("/ideas/%s/files/%s", ideaID, name)
}

// DeleteFile deletes an attached file for good, for the user. Links to it stay
// in the texts and show as plain text. The control agent is told with its next
// prompt, unless only user memos link to the file.
func (a *App) DeleteFile(ideaID, name string) error {
	private, err := a.onlyInUserMemos(ideaID, name)
	if err != nil {
		return err
	}
	if err := a.st.DeleteFile(ideaID, name, !private); err != nil {
		return err
	}
	a.events.publish(ideaID)
	return nil
}

// deletedFilesNoteLocked tells a control agent which files the user deleted
// since a control agent of the idea was last told, and which memos link to
// them, to be put after a message. It is empty if there are none. They count
// as told from now on.
func (a *App) deletedFilesNoteLocked(ideaID string) string {
	names, err := a.st.TakeDeletedFiles(ideaID)
	if err != nil {
		log.Printf("app: deleted files: %v", err)
		return ""
	}
	if len(names) == 0 {
		return ""
	}
	memos, err := a.st.Memos(ideaID)
	if err != nil {
		log.Printf("app: deleted files: %v", err) // tell of the files alone
	}
	memos = withoutArchived(memos, false)
	var b strings.Builder
	b.WriteString("\n\n[note from the app: deleted files]\nThe user deleted these attached files since your last message:")
	for _, name := range names {
		b.WriteString("\n- " + name)
		url := fileURL(ideaID, name)
		var linking []store.Memo
		for _, m := range memos {
			if strings.Contains(m.Content, url) || slices.ContainsFunc(m.Questions, func(q string) bool { return strings.Contains(q, url) }) {
				linking = append(linking, m)
			}
		}
		if len(linking) > 0 {
			b.WriteString(", linked in " + memoNames(linking))
		}
	}
	b.WriteString("\nThey are gone for good: agents can no longer download them, and links to them show as plain text. Do not have them attached again, or memos changed because of it, unless the user asks. If work in progress needs one of them, tell its agent.")
	return b.String()
}
