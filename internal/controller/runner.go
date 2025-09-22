package controller

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"time"
)

type Config struct {
	AnalyzerURL string
	GatewayURL  string
	Interval    time.Duration
}

func Run(cfg Config, stop <-chan struct{}) {
	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			applyOnce(cfg)
		}
	}
}

func applyOnce(cfg Config) {
	// fetch predictions
	resp, err := http.Get(cfg.AnalyzerURL + "/predict")
	if err != nil {
		log.Printf("controller: predict error: %v", err)
		metricApplyErrors.Inc()
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var pr struct {
		ServiceWeights map[string]float64 `json:"serviceWeights"`
	}
	if err := json.Unmarshal(body, &pr); err != nil {
		log.Printf("controller: decode error: %v", err)
		return
	}
	pay, _ := json.Marshal(pr)
	req, _ := http.NewRequest(http.MethodPost, cfg.GatewayURL+"/admin/weights", bytes.NewReader(pay))
	req.Header.Set("Content-Type", "application/json")
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("controller: weights error: %v", err)
		metricApplyErrors.Inc()
		return
	}
	_ = resp2.Body.Close()
	metricApplyTotal.Inc()
	for k, v := range pr.ServiceWeights {
		metricAppliedWeight.WithLabelValues(k).Set(v)
	}
}
