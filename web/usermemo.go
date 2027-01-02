package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// User memos, which the user writes in the browser; see usermemo.ts.

// maxUserMemoSize is how many bytes a form with the text of a user memo may have.
const maxUserMemoSize = 5 << 20

// userMemoText is a user memo as its editor gets it.
type userMemoText struct {
	Version int    `json:"version"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

// createUserMemo adds an empty user memo near the point of the canvas in the
// form, links it to the memo link_to if there is one, and answers with its ID as
// text.
func (s *server) createUserMemo(w http.ResponseWriter, r *http.Request) {
	p, err := readPosition(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	u, err := s.b.CreateUserMemo(r.PathValue("id"), p)
	if err != nil {
		s.fail(w, err)
		return
	}
	if to := r.FormValue("link_to"); to != "" {
		// The memo is there, so it opens even without the link.
		if err := s.b.Link(r.PathValue("id"), to, u.ID); err != nil {
			log.Printf("web: link new user memo %s to %s: %v", u.ID, to, err)
		}
	}
	fmt.Fprint(w, u.ID)
}

// userMemo answers with a user memo's text as JSON.
func (s *server) userMemo(w http.ResponseWriter, r *http.Request) {
	s.sendUserMemo(w, r, http.StatusOK)
}

func (s *server) sendUserMemo(w http.ResponseWriter, r *http.Request, status int) {
	u, err := s.b.UserMemo(r.PathValue("id"), r.PathValue("memo"))
	if err != nil {
		s.fail(w, err)
		return
	}
	sendJSON(w, status, userMemoText{u.Version, u.Title, u.Content})
}

// saveUserMemo stores a user memo's title and content, and answers with what is
// stored. If the version in the form is no longer the memo's, it changes
// nothing, and the status is 412.
func (s *server) saveUserMemo(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUserMemoSize)
	version, err := strconv.Atoi(r.FormValue("version"))
	if err != nil {
		http.Error(w, "The memo has no version, or is too large.", http.StatusBadRequest)
		return
	}
	title := strings.Join(strings.Fields(r.FormValue("title")), " ")
	u, err := s.b.SaveUserMemo(r.PathValue("id"), r.PathValue("memo"), version, title, unixLines(r.FormValue("content")))
	if errors.Is(err, store.ErrConflict) {
		s.sendUserMemo(w, r, http.StatusPreconditionFailed)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	sendJSON(w, http.StatusOK, userMemoText{u.Version, u.Title, u.Content})
}

// preview answers with the HTML of the Markdown in the form, without chips for
// memos and files. usermemo.ts compares and loads texts with it.
func (s *server) preview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUserMemoSize)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The text could not be read.", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, renderMarkdown(unixLines(r.PostFormValue("text"))))
}

// upload stores the form's file "image" or "file", and answers with its URL as
// text.
func (s *server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, store.MaxFileSize+1<<20)
	name := "image"
	f, _, err := r.FormFile(name)
	var a store.Attachment
	if errors.Is(err, http.ErrMissingFile) {
		name = "file"
		file, head, fileErr := r.FormFile(name)
		f, err = file, fileErr
		if err == nil {
			a.Name = head.Filename
		}
		if a.Name == "" {
			a.Name = "file"
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		s.fail(w, store.ErrFileSize)
		return
	}
	if err != nil {
		http.Error(w, "The file could not be read.", http.StatusBadRequest)
		return
	}
	defer f.Close()
	if a.Data, err = io.ReadAll(f); err != nil {
		s.fail(w, err)
		return
	}
	url, err := s.b.AddUpload(r.PathValue("id"), a)
	if err != nil {
		s.fail(w, err)
		return
	}
	fmt.Fprint(w, url)
}

// unixLines undoes that browsers send line breaks in forms as CRLF.
func unixLines(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

func sendJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("web: send JSON: %v", err)
	}
}
