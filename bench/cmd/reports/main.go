// Command reports serves the local benchmark dashboard on loopback.
package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	const port = "8765"
	addr := "127.0.0.1:" + port
	// Serve only the dashboard. Prepared packets and source files stay private.
	const dashboard = "report/index.html"
	if _, err := os.Stat(dashboard); err != nil {
		log.Fatalf("%v. Run the suite first (see bench/README.md).", err)
	}
	serve := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		http.ServeFile(w, r, dashboard)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", serve)
	mux.HandleFunc("GET /dashboard.html", serve)
	log.Printf("Reports at http://%s/", addr)
	if proxy := os.Getenv("VSCODE_PROXY_URI"); strings.Contains(proxy, "{{port}}") {
		log.Printf("Editor link %s", strings.ReplaceAll(proxy, "{{port}}", port))
	}
	server := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
