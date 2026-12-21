// Package feed passes input to a process while it runs.
package feed

import (
	"bytes"
	"io"
	"os/exec"
	"sync"
)

// Feed is an io.Reader for what is written to it. Read waits until there is
// something or the feed is closed; Write never waits. It is safe for
// concurrent use.
type Feed struct {
	mu     sync.Mutex
	cond   *sync.Cond
	buf    bytes.Buffer
	closed bool
}

// New returns an empty Feed.
func New() *Feed {
	f := &Feed{}
	f.cond = sync.NewCond(&f.mu)
	return f
}

// Write adds b to the feed. It fails with io.ErrClosedPipe if the feed is
// closed.
func (f *Feed) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, io.ErrClosedPipe
	}
	f.cond.Broadcast()
	return f.buf.Write(b)
}

// Close ends the feed: once what was written before has been read, Read
// returns io.EOF. Closing it again does nothing.
func (f *Feed) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	f.cond.Broadcast()
	return nil
}

// Read implements io.Reader.
func (f *Feed) Read(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for f.buf.Len() == 0 && !f.closed {
		f.cond.Wait()
	}
	return f.buf.Read(b) // io.EOF if it is empty
}

// Start starts cmd with stdin as its standard input; nil means none. Unlike
// with cmd.Stdin, cmd.Wait does not wait until stdin ends: a goroutine may go
// on reading it until then.
func Start(cmd *exec.Cmd, stdin io.Reader) error {
	if stdin == nil {
		return cmd.Start()
	}
	w, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		io.Copy(w, stdin) // fails if the process has ended
		w.Close()
	}()
	return nil
}
