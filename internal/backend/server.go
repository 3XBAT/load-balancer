// Package backend реализует универсальный тестовый backend-сервер
// с настраиваемой задержкой и троттлингом.
package backend

import (
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/example/vkr-ml-lb/internal/config"
)

// Server — тестовый backend-сервер с настраиваемым поведением.
type Server struct {
	cfg            config.ServerConfig
	throttleActive int32
	throttleEnd    int64
}

// New создаёт новый backend-сервер по конфигурации.
func New(cfg config.ServerConfig) *Server {
	return &Server{cfg: cfg}
}

// Run запускает HTTP-сервер и блокируется до ошибки.
// Для запуска в горутине используйте go srv.Run().
func (s *Server) Run() error {
	if s.cfg.Throttle.Enabled {
		go s.throttleLoop()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleRequest)

	addr := fmt.Sprintf(":%d", s.cfg.Port)
	log.Printf("[%s] listening on %s (latency %d-%dms, throttle=%v)",
		s.cfg.Name, addr, s.cfg.Latency.MinMs, s.cfg.Latency.MaxMs, s.cfg.Throttle.Enabled)

	return http.ListenAndServe(addr, mux)
}

func (s *Server) handleRequest(w http.ResponseWriter, r *http.Request) {
	latencyRange := s.cfg.Latency.MaxMs - s.cfg.Latency.MinMs
	base := s.cfg.Latency.MinMs
	if latencyRange > 0 {
		base += rand.Intn(latencyRange + 1)
	}

	// Проверяем троттлинг
	if s.cfg.Throttle.Enabled {
		now := time.Now().Unix()
		if atomic.LoadInt32(&s.throttleActive) == 1 && now < atomic.LoadInt64(&s.throttleEnd) {
			if rand.Intn(100) < s.cfg.Throttle.ChancePct {
				base += s.cfg.Throttle.ExtraLatencyMs
			}
		}
	}

	time.Sleep(time.Duration(base) * time.Millisecond)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"service": s.cfg.Name,
		"ts":      time.Now().UnixNano(),
	})
}

func (s *Server) throttleLoop() {
	for {
		// Ждём интервал между событиями
		time.Sleep(time.Duration(s.cfg.Throttle.IntervalSec) * time.Second)

		duration := s.cfg.Throttle.DurationSec

		// Активируем троттлинг
		atomic.StoreInt32(&s.throttleActive, 1)
		atomic.StoreInt64(&s.throttleEnd, time.Now().Unix()+int64(duration))
		log.Printf("[%s] THROTTLE ON for %ds", s.cfg.Name, duration)

		// Ждём окончания
		time.Sleep(time.Duration(duration) * time.Second)

		// Деактивируем
		atomic.StoreInt32(&s.throttleActive, 0)
		log.Printf("[%s] THROTTLE OFF", s.cfg.Name)
	}
}
