// Command thoughttree runs the thoughttree app: the web UI for now.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/severinraez/thoughttree/web"
)

func main() {
	addr := flag.String("addr", "localhost:8080", "address to listen on")
	ideas := flag.String("ideas", "", "directory that holds the ideas, one folder per idea (required)")
	flag.Parse()

	if *ideas == "" {
		log.Fatal("-ideas is required")
	}
	ideasDir, err := filepath.Abs(*ideas)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(ideasDir, 0o755); err != nil {
		log.Fatal(err)
	}

	log.Printf("ideas in %s", ideasDir)
	log.Printf("listening on http://%s", *addr)
	log.Fatal(http.ListenAndServe(*addr, web.Handler()))
}
