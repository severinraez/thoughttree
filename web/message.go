package web

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/severinraez/thoughttree/store"
)

const (
	// maxAttachments is how many images and other files one message may have.
	maxAttachments = 10
	// maxMessageSize is how many bytes a message form may have: its files and
	// plenty of text.
	maxMessageSize = maxAttachments*store.MaxFileSize + 5<<20
	// maxMessageMemory is how much of a form is kept in memory while it is
	// read; the rest goes to temporary files.
	maxMessageMemory = 32 << 20
)

// attachmentName is what the form fields with a message's files are called:
// "attachment:" for images to show in the text, "file:" for any other file.
// The text refers to a file by its field's name. The random part, made by
// composer.ts, keeps anything the user typed from being taken for one.
var attachmentName = regexp.MustCompile(`^(attachment|file):[0-9a-f]{32}$`)

// message is what a composer sends.
type message struct {
	text  string                      // Markdown
	files map[string]store.Attachment // by what text refers to them with
}

// badMessage is an error in a message form, answered with status.
type badMessage struct {
	status int
	text   string
}

func (e badMessage) Error() string { return e.text }

// readMessage reads the message in the form that r posts: the field "text" and
// a file for each image. Other fields can be read from r afterwards. Errors are
// for fail.
func readMessage(w http.ResponseWriter, r *http.Request) (message, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxMessageSize)
	if err := r.ParseMultipartForm(maxMessageMemory); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return message{}, badMessage{http.StatusRequestEntityTooLarge,
				fmt.Sprintf("The message is too large: it may have %d MB.", maxMessageSize>>20)}
		}
		return message{}, badMessage{http.StatusBadRequest, "The form could not be read."}
	}
	// Browsers send line breaks in form fields as CRLF.
	m := message{
		text:  strings.TrimSpace(strings.ReplaceAll(r.FormValue("text"), "\r\n", "\n")),
		files: map[string]store.Attachment{},
	}
	if r.MultipartForm == nil {
		return m, nil
	}
	if len(r.MultipartForm.File) > maxAttachments {
		return message{}, badMessage{http.StatusBadRequest, fmt.Sprintf("A message may have %d images and files.", maxAttachments)}
	}
	for name, files := range r.MultipartForm.File {
		if !attachmentName.MatchString(name) || len(files) != 1 || !strings.Contains(m.text, name) {
			return message{}, badMessage{http.StatusBadRequest, "The message has a file that its text does not refer to."}
		}
		f, err := files[0].Open()
		if err != nil {
			return message{}, fmt.Errorf("read attached file: %w", err)
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			return message{}, fmt.Errorf("read attached file: %w", err)
		}
		a := store.Attachment{Data: data}
		if strings.HasPrefix(name, "file:") {
			a.Name = cmp.Or(files[0].Filename, "file")
		}
		m.files[name] = a
	}
	return m, nil
}

// image serves an image of an idea.
func (s *server) image(w http.ResponseWriter, r *http.Request) {
	img, err := s.b.Image(r.PathValue("id"), r.PathValue("name"))
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", img.Type)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// What a name stands for never changes.
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(img.Data))
}
