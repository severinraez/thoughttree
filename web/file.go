package web

import (
	"bytes"
	"net/http"
	"strings"
	"time"
)

// file serves a file that an agent or the user attached. The browser shows plain
// text, such as logs, source code and JSON. It downloads everything else, so
// that an HTML page or SVG cannot run scripts with the app's origin.
func (s *server) file(w http.ResponseWriter, r *http.Request) {
	data, err := s.b.File(r.PathValue("id"), r.PathValue("name"))
	if err != nil {
		s.fail(w, err)
		return
	}
	h := w.Header()
	// Going by the content. HTML and XML have types of their own.
	if typ, ok := shownType(data); ok {
		h.Set("Content-Type", typ)
	} else {
		h.Set("Content-Type", "application/octet-stream")
		// Without a name: the browser takes it from the URL.
		h.Set("Content-Disposition", "attachment")
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	// The user may delete the file.
	h.Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

// shownType returns the content type of a file that begins with start, and
// whether the browser shows it, rather than downloading it.
func shownType(start []byte) (string, bool) {
	typ := http.DetectContentType(start)
	return typ, strings.HasPrefix(typ, "text/plain")
}

// deleteFile deletes an attached file. Like move, it answers without a page:
// the change event takes the file's chips off it.
func (s *server) deleteFile(w http.ResponseWriter, r *http.Request) {
	if err := s.b.DeleteFile(r.PathValue("id"), r.PathValue("name")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
