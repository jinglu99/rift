package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
)

// version is set by `make build` from the VERSION file.
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	addr := flag.String("addr", ":8080", "listen address")
	flag.Parse()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	log.Printf("rift-server %s listening on %s", version, *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
