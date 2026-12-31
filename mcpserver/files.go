package mcpserver

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"

	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/store"
)

// upload takes the file an agent sends with the command from add_file or
// add_image and answers with the Markdown reference to it, or with the one from
// create_memo or update_memo and answers with what became of the memo. The code in the URL
// is the authorization, so the agent's token stays out of its commands.
func upload(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := r.PathValue("code")
		t, err := a.StartTransfer(code, true)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		var data []byte
		if r.ContentLength > t.MaxSize() {
			// Before reading: curl then stops sending and shows the answer.
			err = &http.MaxBytesError{Limit: t.MaxSize()}
		} else {
			data, err = io.ReadAll(http.MaxBytesReader(w, r.Body, t.MaxSize()))
		}
		var answer string
		if err == nil {
			answer, err = a.FinishUpload(t, data)
		}
		if err == nil {
			fmt.Fprintln(w, answer)
			return
		}
		a.RetryTransfer(code, t)
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			http.Error(w, fmt.Sprintf("refused: larger than %d MB", tooLarge.Limit>>20), http.StatusRequestEntityTooLarge)
		case errors.Is(err, store.ErrImageType):
			http.Error(w, "refused: "+err.Error()+". Use add_file for other files", http.StatusUnsupportedMediaType)
		case t.ForMemo():
			http.Error(w, "refused: "+err.Error(), http.StatusUnprocessableEntity)
		default:
			log.Printf("mcpserver: upload: %v", err)
			http.Error(w, "upload failed: "+err.Error(), http.StatusInternalServerError)
		}
	}
}

// download sends the file an agent asks for with the command from get_file.
func download(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := r.PathValue("code")
		t, err := a.StartTransfer(code, false)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		data, err := a.ReadDownload(t)
		if err != nil {
			a.RetryTransfer(code, t)
			log.Printf("mcpserver: download: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if _, err := w.Write(data); err != nil {
			a.RetryTransfer(code, t)
		}
	}
}
