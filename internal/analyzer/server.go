package analyzer

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/example/vkr-ml-lb/internal/bandit"
	"github.com/example/vkr-ml-lb/internal/types"
)

// Store хранит исторические метрики для каждого сервиса.
type Store struct {
	mu      sync.Mutex
	perSvc  map[string][]types.MetricSample
	maxKeep int
}

// NewStore создает новое хранилище метрик.
func NewStore(maxKeep int) *Store {
	return &Store{perSvc: make(map[string][]types.MetricSample), maxKeep: maxKeep}
}

// Add добавляет новую метрику в хранилище.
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

// Server - HTTP сервер анализатора с Thompson Sampling.
type Server struct {
	store    *Store
	thompson *bandit.ThompsonSampler

	// Prometheus метрики
	rpsHist     *prometheus.SummaryVec
	avgLat      *prometheus.GaugeVec
	predW       *prometheus.GaugeVec
	tsAlpha     *prometheus.GaugeVec
	tsBeta      *prometheus.GaugeVec
	tsExpReward *prometheus.GaugeVec
	tsUncert    *prometheus.GaugeVec
	tsSuccRate  *prometheus.GaugeVec
}

// NewServer создает новый сервер анализатора с заданной конфигурацией Thompson Sampling.
func NewServer(tsCfg bandit.Config) *Server {
	// Базовые метрики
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
		Help: "Predicted weight per service (Thompson Sampling)",
	}, []string{"service"})

	// Thompson Sampling метрики
	tsAlpha := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "thompson_sampling_alpha",
		Help: "Thompson Sampling Alpha parameter (successes + prior)",
	}, []string{"service"})

	tsBeta := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "thompson_sampling_beta",
		Help: "Thompson Sampling Beta parameter (failures + prior)",
	}, []string{"service"})

	tsExpReward := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "thompson_sampling_expected_reward",
		Help: "Thompson Sampling expected reward E[X] = α/(α+β)",
	}, []string{"service"})

	tsUncert := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "thompson_sampling_uncertainty",
		Help: "Thompson Sampling uncertainty (standard deviation)",
	}, []string{"service"})

	tsSuccRate := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "thompson_sampling_success_rate",
		Help: "Thompson Sampling success rate (low latency requests / total)",
	}, []string{"service"})

	prometheus.MustRegister(rps, avg, pred)
	prometheus.MustRegister(tsAlpha, tsBeta, tsExpReward, tsUncert, tsSuccRate)

	log.Printf("Thompson Sampling config: threshold=%.1fms, decay=%.4f, minWeight=%.2f",
		tsCfg.LatencyThreshold, tsCfg.Decay, tsCfg.MinWeight)

	return &Server{
		store:       NewStore(512),
		thompson:    bandit.NewThompsonSampler(tsCfg),
		rpsHist:     rps,
		avgLat:      avg,
		predW:       pred,
		tsAlpha:     tsAlpha,
		tsBeta:      tsBeta,
		tsExpReward: tsExpReward,
		tsUncert:    tsUncert,
		tsSuccRate:  tsSuccRate,
	}
}

// Routes регистрирует HTTP маршруты.
func (s *Server) Routes(mux *http.ServeMux) {
	mux.HandleFunc("/ingest", s.handleIngest)
	mux.HandleFunc("/predict", s.handlePredict)
	mux.HandleFunc("/thompson/stats", s.handleThompsonStats)
	mux.HandleFunc("/thompson/reset", s.handleThompsonReset)
}

// handleIngest обрабатывает входящие метрики.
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

	// Сохраняем в историю
	s.store.Add(m)

	// Обновляем Thompson Sampling
	s.thompson.Update(string(m.Service), m.LatencyMs)

	// Обновляем базовые метрики
	s.rpsHist.WithLabelValues(string(m.Service)).Observe(m.RPS)
	s.avgLat.WithLabelValues(string(m.Service)).Set(m.LatencyMs)

	// Обновляем метрики Thompson Sampling
	s.updateThompsonMetrics()

	w.WriteHeader(http.StatusNoContent)
}

// handlePredict возвращает предсказанные веса на основе Thompson Sampling.
func (s *Server) handlePredict(w http.ResponseWriter, r *http.Request) {
	// Сэмплируем веса из Beta-распределений
	weights := s.thompson.SampleWeights()

	// Если нет данных, возвращаем равные веса
	if len(weights) == 0 {
		s.store.mu.Lock()
		for svc := range s.store.perSvc {
			weights[svc] = 1.0
		}
		s.store.mu.Unlock()
	}

	// Нормализуем веса для процентного распределения
	var total float64
	for _, w := range weights {
		total += w
	}

	if total > 0 {
		for svc := range weights {
			weights[svc] = weights[svc] / total * 2.0 // масштабируем для ~1.0 среднего
		}
	}

	// Обновляем метрики предсказаний
	for svc, w := range weights {
		s.predW.WithLabelValues(svc).Set(w)
	}

	// Логируем для отладки
	stats := s.thompson.GetStats()
	for svc, stat := range stats {
		log.Printf("Thompson Sampling [%s]: α=%.2f β=%.2f E[X]=%.3f uncertainty=%.3f weight=%.3f",
			svc, stat.Alpha, stat.Beta, stat.ExpectedReward, stat.Uncertainty, weights[svc])
	}

	resp := types.Prediction{ServiceWeights: weights}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// handleThompsonStats возвращает детальную статистику Thompson Sampling.
func (s *Server) handleThompsonStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	stats := s.thompson.GetStats()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(stats)
}

// handleThompsonReset сбрасывает накопленные данные Thompson Sampling.
func (s *Server) handleThompsonReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	s.thompson.Reset()
	log.Printf("Thompson Sampling reset")

	w.WriteHeader(http.StatusNoContent)
}

// updateThompsonMetrics обновляет Prometheus метрики Thompson Sampling.
func (s *Server) updateThompsonMetrics() {
	stats := s.thompson.GetStats()

	for svc, stat := range stats {
		s.tsAlpha.WithLabelValues(svc).Set(stat.Alpha)
		s.tsBeta.WithLabelValues(svc).Set(stat.Beta)
		s.tsExpReward.WithLabelValues(svc).Set(stat.ExpectedReward)
		s.tsUncert.WithLabelValues(svc).Set(stat.Uncertainty)
		s.tsSuccRate.WithLabelValues(svc).Set(stat.SuccessRate)
	}
}
