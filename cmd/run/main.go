// Единая точка входа для запуска всех компонентов системы.
// Использование: go run ./cmd/run config.yaml
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/example/vkr-ml-lb/internal/analyzer"
	"github.com/example/vkr-ml-lb/internal/backend"
	"github.com/example/vkr-ml-lb/internal/proxy"
	"github.com/example/vkr-ml-lb/internal/bandit"
	"github.com/example/vkr-ml-lb/internal/config"
	"github.com/example/vkr-ml-lb/internal/controller"
	"github.com/example/vkr-ml-lb/internal/loadgen"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s <config.yaml>\n", os.Args[0])
		os.Exit(1)
	}

	cfg, err := config.Load(os.Args[1])
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	log.Printf("=== Starting load balancer demo ===")
	log.Printf("Servers: %d, Proxy: :%d, Analyzer: :%d",
		len(cfg.Servers), cfg.Proxy.Port, cfg.Analyzer.Port)

	// --- 1. Запускаем backend-серверы ---
	for _, sc := range cfg.Servers {
		srv := backend.New(sc)
		go func() {
			if err := srv.Run(); err != nil {
				log.Fatalf("backend %q failed: %v", sc.Name, err)
			}
		}()
	}

	// --- 2. Запускаем Analyzer ---
	analyzerAddr := fmt.Sprintf(":%d", cfg.Analyzer.Port)
	analyzerURL := fmt.Sprintf("http://localhost:%d", cfg.Analyzer.Port)

	tsCfg := bandit.Config{
		Decay:            cfg.Analyzer.ThompsonSampling.Decay,
		LatencyThreshold: cfg.Analyzer.ThompsonSampling.LatencyThresholdMs,
		MinWeight:        cfg.Analyzer.ThompsonSampling.MinWeight,
		PriorAlpha:       1.0,
		PriorBeta:        1.0,
	}

	analyzerSrv := analyzer.NewServer(tsCfg)
	analyzerMux := http.NewServeMux()
	analyzerSrv.Routes(analyzerMux)
	go func() {
		log.Printf("[analyzer] listening on %s", analyzerAddr)
		if err := http.ListenAndServe(analyzerAddr, analyzerMux); err != nil {
			log.Fatalf("analyzer failed: %v", err)
		}
	}()

	// --- 3. Запускаем Proxy ---
	proxyAddr := fmt.Sprintf(":%d", cfg.Proxy.Port)
	proxyURL := fmt.Sprintf("http://localhost:%d", cfg.Proxy.Port)

	targets := make([]balancer.WeightedTarget, len(cfg.Servers))
	for i, sc := range cfg.Servers {
		targets[i] = balancer.WeightedTarget{
			Name:   sc.Name,
			URL:    fmt.Sprintf("http://localhost:%d", sc.Port),
			Weight: 1,
		}
	}

	proxy := balancer.NewProxy(balancer.Config{
		Targets:     targets,
		AnalyzerURL: analyzerURL,
	})

	proxyMux := http.NewServeMux()
	proxy.Routes(proxyMux)
	proxyMux.Handle("/metrics", promhttp.Handler())
	go func() {
		log.Printf("[proxy] listening on %s", proxyAddr)
		if err := http.ListenAndServe(proxyAddr, proxyMux); err != nil {
			log.Fatalf("proxy failed: %v", err)
		}
	}()

	// --- 4. Запускаем Controller ---
	controllerStop := make(chan struct{})
	go controller.Run(controller.Config{
		AnalyzerURL: analyzerURL,
		ProxyURL:    proxyURL,
		Interval:    cfg.Controller.Interval,
	}, controllerStop)
	log.Printf("[controller] started (interval=%s)", cfg.Controller.Interval)

	// --- 5. Запускаем LoadGen ---
	loadgenStop := make(chan struct{})
	go loadgen.Run(cfg.LoadGen, proxyURL+"/", loadgenStop)

	// --- Ждём сигнала завершения ---
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	log.Printf("=== Shutting down ===")
	close(controllerStop)
	close(loadgenStop)
}
