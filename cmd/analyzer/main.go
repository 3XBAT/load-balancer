package main

import (
	"log"
	"net/http"
	"os"

	"github.com/example/vkr-ml-lb/internal/analyzer"
)

func main() {
	addr := ":8090"
	if v := os.Getenv("ANALYZER_ADDR"); v != "" {
		addr = v
	}
	srv := analyzer.NewServer()
	mux := http.NewServeMux()
	srv.Routes(mux)
	log.Printf("analyzer listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
