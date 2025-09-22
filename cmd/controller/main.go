package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/example/vkr-ml-lb/internal/controller"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
	analyzerURL := getenv("ANALYZER_URL", "http://localhost:8090")
	gatewayURL := getenv("GATEWAY_URL", "http://localhost:8080")
	stop := make(chan struct{})
	go controller.Run(controller.Config{
		AnalyzerURL: analyzerURL,
		GatewayURL:  gatewayURL,
		Interval:    5 * time.Second,
	}, stop)
	go func() {
		http.Handle("/metrics", promhttp.Handler())
		_ = http.ListenAndServe(":9100", nil)
	}()
	log.Printf("controller started: analyzer=%s gateway=%s", analyzerURL, gatewayURL)
	select {}
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
