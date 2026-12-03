// Package web serves thoughttree's web UI: server-rendered HTML templates and
// static files, both embedded in the binary.
package web

//go:generate tailwindcss -i input.css -o static/app.css --minify

import (
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

var funcs = template.FuncMap{
	// tokens formats a token count compactly, for example 112400 as "112k".
	"tokens": func(n int) string {
		switch {
		case n >= 1_000_000:
			return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
		case n >= 1000:
			return fmt.Sprintf("%dk", n/1000)
		default:
			return fmt.Sprint(n)
		}
	},
	// percent returns n as a percentage of total, capped at 100.
	"percent": func(n, total int) int {
		if total == 0 {
			return 0
		}
		return min(100, n*100/total)
	},
}

// Handler returns the web UI's HTTP handler. For now it shows mock data.
func Handler() http.Handler {
	tmpl := template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"))
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err) // cannot happen: the directory is embedded
	}

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if err := tmpl.ExecuteTemplate(w, "idea", mockPage()); err != nil {
			log.Printf("render idea: %v", err)
		}
	})
	return mux
}
