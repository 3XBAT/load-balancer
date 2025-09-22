package main

import (
	"encoding/json"
	"log"
	"math/rand"
	"net/http"
	"os"
	"time"
)

func main() {
	addr := ":9001"
	if v := os.Getenv("BACKEND_A_ADDR"); v != "" {
		addr = v
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// emulate stable fast service with rare occasional spikes
		base := 50 + rand.Intn(50)
		if rand.Intn(50) == 0 { // ~2% очень редкие всплески
			base += 100
			log.Printf("backend-a: occasional spike +100ms")
		}
		time.Sleep(time.Duration(base) * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"service": "backend-a", "ts": time.Now().UnixNano()})
	})
	log.Printf("backend-a listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
