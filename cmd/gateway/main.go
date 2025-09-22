package main

import (
	"log"
	"net/http"
	"os"

	"github.com/example/vkr-ml-lb/internal/balancer"
	"github.com/example/vkr-ml-lb/internal/gateway"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
	addr := ":8080"
	if v := os.Getenv("GATEWAY_ADDR"); v != "" {
		addr = v
	}
	analyzerURL := os.Getenv("ANALYZER_URL")
	aURL := getenv("BACKEND_A_URL", "http://localhost:9001")
	bURL := getenv("BACKEND_B_URL", "http://localhost:9002")
	srv := gateway.NewServer(gateway.Config{Targets: []balancer.WeightedTarget{
		{Name: "backend-a", URL: aURL, Weight: 1},
		{Name: "backend-b", URL: bURL, Weight: 1},
	}, AnalyzerURL: analyzerURL})
	mux := http.NewServeMux()
	srv.Routes(mux)
	mux.Handle("/metrics", promhttp.Handler())
	log.Printf("gateway listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
