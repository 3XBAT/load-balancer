package balancer

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"
)

// Config содержит конфигурацию для обратного прокси-балансировщика.
type Config struct {
	Targets     []WeightedTarget
	AnalyzerURL string
}

// Proxy — обратный прокси с балансировкой нагрузки (Smooth WRR).
type Proxy struct {
	mu     sync.RWMutex
	cfg    Config
	bal    *SmoothWRR
	byName map[string]*httputil.ReverseProxy
	reqCnt map[string]uint64
}

// NewProxy создаёт новый балансирующий прокси.
func NewProxy(cfg Config) *Proxy {
	p := &Proxy{cfg: cfg, byName: map[string]*httputil.ReverseProxy{}, reqCnt: map[string]uint64{}}
	p.rebuild()
	return p
}

func (p *Proxy) rebuild() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.byName = map[string]*httputil.ReverseProxy{}
	for _, t := range p.cfg.Targets {
		u, err := url.Parse(t.URL)
		if err != nil {
			log.Printf("bad target %s: %v", t.Name, err)
			continue
		}
		rp := httputil.NewSingleHostReverseProxy(u)
		base := http.DefaultTransport
		tName := t.Name
		rp.Transport = roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			start := time.Now()
			resp, err := base.RoundTrip(req)
			dur := time.Since(start)
			go p.postIngest(tName, dur)
			metricProxyLatency.WithLabelValues(tName).Observe(float64(dur.Milliseconds()))
			if resp != nil {
				metricProxyRequests.WithLabelValues(tName, http.StatusText(resp.StatusCode)).Inc()
			} else {
				metricProxyRequests.WithLabelValues(tName, "transport_error").Inc()
			}
			p.mu.Lock()
			p.reqCnt[tName]++
			p.mu.Unlock()
			return resp, err
		})
		p.byName[t.Name] = rp
	}
	p.bal = NewSmoothWRR(p.cfg.Targets)
}

// Routes регистрирует HTTP-маршруты балансировщика.
func (p *Proxy) Routes(mux *http.ServeMux) {
	mux.HandleFunc("/admin/weights", p.handleWeights)
	mux.HandleFunc("/", p.handleProxy)
}

func (p *Proxy) handleWeights(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		p.mu.RLock()
		resp := struct {
			ServiceWeights map[string]float64 `json:"serviceWeights"`
		}{ServiceWeights: map[string]float64{}}
		for _, t := range p.cfg.Targets {
			resp.ServiceWeights[t.Name] = t.Weight
		}
		p.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
		return
	case http.MethodPost:
		var req struct {
			ServiceWeights map[string]float64 `json:"serviceWeights"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		p.mu.Lock()
		for i := range p.cfg.Targets {
			if wv, ok := req.ServiceWeights[p.cfg.Targets[i].Name]; ok {
				p.cfg.Targets[i].Weight = wv
			}
		}
		p.mu.Unlock()
		p.rebuild()
		// export gauges
		p.mu.RLock()
		var total float64
		for _, t := range p.cfg.Targets {
			total += t.Weight
		}
		for _, t := range p.cfg.Targets {
			metricWeight.WithLabelValues(t.Name).Set(t.Weight)
			if total > 0 {
				metricWeightPercent.WithLabelValues(t.Name).Set(100.0 * t.Weight / total)
			}
		}
		var sum uint64
		for _, v := range p.reqCnt {
			sum += v
		}
		if sum > 0 {
			for name, v := range p.reqCnt {
				metricTrafficSharePercent.WithLabelValues(name).Set(100.0 * float64(v) / float64(sum))
			}
		}
		p.mu.RUnlock()
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
}

func (p *Proxy) handleProxy(w http.ResponseWriter, r *http.Request) {
	t := p.bal.Next()
	if t == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	p.mu.RLock()
	rp := p.byName[t.Name]
	p.mu.RUnlock()
	if rp == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	rp.ServeHTTP(w, r)
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (p *Proxy) postIngest(service string, d time.Duration) {
	if p.cfg.AnalyzerURL == "" {
		return
	}
	body := map[string]any{
		"service":    service,
		"rps":        1.0,
		"latency_ms": float64(d.Milliseconds()),
	}
	buf, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, p.cfg.AnalyzerURL+"/ingest", bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}
