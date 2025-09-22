package gateway

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"

	"github.com/example/vkr-ml-lb/internal/balancer"
)

type Config struct {
	Targets     []balancer.WeightedTarget
	AnalyzerURL string
}

type Server struct {
	mu     sync.RWMutex
	cfg    Config
	bal    *balancer.SmoothWRR
	byName map[string]*httputil.ReverseProxy
	reqCnt map[string]uint64
}

func NewServer(cfg Config) *Server {
	s := &Server{cfg: cfg, byName: map[string]*httputil.ReverseProxy{}, reqCnt: map[string]uint64{}}
	s.rebuild()
	return s
}

func (s *Server) rebuild() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byName = map[string]*httputil.ReverseProxy{}
	for _, t := range s.cfg.Targets {
		u, err := url.Parse(t.URL)
		if err != nil {
			log.Printf("bad target %s: %v", t.Name, err)
			continue
		}
		rp := httputil.NewSingleHostReverseProxy(u)
		// instrument transport to measure latency and send to analyzer
		base := http.DefaultTransport
		rp.Transport = roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			start := time.Now()
			resp, err := base.RoundTrip(req)
			dur := time.Since(start)
			go s.postIngest(t.Name, dur)
			metricProxyLatency.WithLabelValues(t.Name).Observe(float64(dur.Milliseconds()))
			if resp != nil {
				metricProxyRequests.WithLabelValues(t.Name, http.StatusText(resp.StatusCode)).Inc()
			} else {
				metricProxyRequests.WithLabelValues(t.Name, "transport_error").Inc()
			}
			s.mu.Lock()
			s.reqCnt[t.Name]++
			s.mu.Unlock()
			return resp, err
		})
		s.byName[t.Name] = rp
	}
	s.bal = balancer.NewSmoothWRR(s.cfg.Targets)
}

func (s *Server) Routes(mux *http.ServeMux) {
	mux.HandleFunc("/admin/weights", s.handleWeights)
	mux.HandleFunc("/", s.handleProxy)
}

func (s *Server) handleWeights(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		resp := struct {
			ServiceWeights map[string]float64 `json:"serviceWeights"`
		}{ServiceWeights: map[string]float64{}}
		for _, t := range s.cfg.Targets {
			resp.ServiceWeights[t.Name] = t.Weight
		}
		s.mu.RUnlock()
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
		s.mu.Lock()
		for i := range s.cfg.Targets {
			if wv, ok := req.ServiceWeights[s.cfg.Targets[i].Name]; ok {
				s.cfg.Targets[i].Weight = wv
			}
		}
		s.mu.Unlock()
		s.rebuild()
		// export gauges
		s.mu.RLock()
		var total float64
		for _, t := range s.cfg.Targets {
			total += t.Weight
		}
		for _, t := range s.cfg.Targets {
			metricWeight.WithLabelValues(t.Name).Set(t.Weight)
			if total > 0 {
				metricWeightPercent.WithLabelValues(t.Name).Set(100.0 * t.Weight / total)
			}
		}
		// observed traffic share since start
		var sum uint64
		for _, v := range s.reqCnt {
			sum += v
		}
		if sum > 0 {
			for name, v := range s.reqCnt {
				metricTrafficSharePercent.WithLabelValues(name).Set(100.0 * float64(v) / float64(sum))
			}
		}
		s.mu.RUnlock()
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
}

func (s *Server) handleProxy(w http.ResponseWriter, r *http.Request) {
	t := s.bal.Next()
	if t == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	s.mu.RLock()
	p := s.byName[t.Name]
	s.mu.RUnlock()
	if p == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	p.ServeHTTP(w, r)
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (s *Server) postIngest(service string, d time.Duration) {
	if s.cfg.AnalyzerURL == "" {
		return
	}
	body := map[string]any{
		"service":    service,
		"rps":        1.0,
		"latency_ms": float64(d.Milliseconds()),
	}
	buf, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, s.cfg.AnalyzerURL+"/ingest", bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}
