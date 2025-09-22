package analyzer

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/example/vkr-ml-lb/internal/ml"
	"github.com/example/vkr-ml-lb/internal/types"
)

type Store struct {
	mu      sync.Mutex
	perSvc  map[string][]types.MetricSample
	maxKeep int
}

func NewStore(maxKeep int) *Store {
	return &Store{perSvc: make(map[string][]types.MetricSample), maxKeep: maxKeep}
}

func (s *Store) Add(m types.MetricSample) {
	s.mu.Lock()
	defer s.mu.Unlock()
	arr := s.perSvc[string(m.Service)]
	arr = append(arr, m)
	if len(arr) > s.maxKeep {
		arr = arr[len(arr)-s.maxKeep:]
	}
	s.perSvc[string(m.Service)] = arr
}

type Server struct {
	store   *Store
	rpsHist *prometheus.SummaryVec
	avgLat  *prometheus.GaugeVec
	predW   *prometheus.GaugeVec
}

func NewServer() *Server {
	rps := prometheus.NewSummaryVec(prometheus.SummaryOpts{
		Name:       "ingest_rps",
		Help:       "Ingested RPS per service",
		Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01},
	}, []string{"service"})
	avg := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "analyzer_avg_latency_ms",
		Help: "Average observed latency per service",
	}, []string{"service"})
	pred := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "analyzer_predicted_weight",
		Help: "Predicted weight per service",
	}, []string{"service"})
	prometheus.MustRegister(rps)
	prometheus.MustRegister(avg)
	prometheus.MustRegister(pred)
	return &Server{
		store:   NewStore(512),
		rpsHist: rps,
		avgLat:  avg,
		predW:   pred,
	}
}

func (s *Server) Routes(mux *http.ServeMux) {
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/ingest", s.handleIngest)
	mux.HandleFunc("/predict", s.handlePredict)
}

func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var m types.MetricSample
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if m.UnixSec == 0 {
		m.UnixSec = time.Now().Unix()
	}
	s.store.Add(m)
	s.rpsHist.WithLabelValues(string(m.Service)).Observe(m.RPS)
	s.avgLat.WithLabelValues(string(m.Service)).Set(m.LatencyMs)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePredict(w http.ResponseWriter, r *http.Request) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	weights := map[string]float64{}
	// простая эвристика: прогноз RPS линейной регрессией по времени; веса ∝ прогнозу, но инвертируем для латентности
	var total float64
	for svc, arr := range s.store.perSvc {
		if len(arr) < 2 {
			weights[svc] = 1
			total += 1
			continue
		}
		pts := make([]ml.Point, 0, len(arr))
		var avgLatency float64
		for _, m := range arr {
			pts = append(pts, ml.Point{X: float64(m.UnixSec), Y: m.RPS})
			avgLatency += m.LatencyMs
		}
		avgLatency /= float64(len(arr))
		a, b := ml.FitLinearAB(pts)
		pred := ml.PredictLinear(a, b, float64(time.Now().Unix()+30))
		if pred < 0 {
			pred = 0
		}
		// учитывать латентность: тяжёлые (большая latency) получают меньшую долю
		penalty := 1.0
		if avgLatency > 0 {
			penalty = 100.0 / (100.0 + avgLatency) // 0..1
		}
		wv := (1 + pred) * penalty
		if wv < 0.1 {
			wv = 0.1
		}
		weights[svc] = wv
		s.predW.WithLabelValues(svc).Set(wv)
		total += weights[svc]
	}
	if total == 0 {
		for k := range weights {
			weights[k] = 1
		}
	}
	resp := types.Prediction{ServiceWeights: weights}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}
