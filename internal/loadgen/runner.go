// Package loadgen реализует генератор нагрузки с настраиваемыми паттернами.
package loadgen

import (
	"io"
	"log"
	"math"
	"math/rand"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/example/vkr-ml-lb/internal/config"
)

// Run запускает генератор нагрузки. Блокируется до получения сигнала в stop.
func Run(cfg config.LoadGenConfig, targetURL string, stop <-chan struct{}) {
	log.Printf("[loadgen] target=%s pattern=%s rps=%d peak=%d period=%s",
		targetURL, cfg.Pattern, cfg.RPS, cfg.Peak, cfg.Period)

	var ok, fail uint64

	// Логгирование статистики раз в секунду
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				o := atomic.SwapUint64(&ok, 0)
				f := atomic.SwapUint64(&fail, 0)
				log.Printf("[loadgen] last 1s: ok=%d fail=%d", o, f)
			}
		}
	}()

	client := &http.Client{Timeout: 2 * time.Second}
	start := time.Now()

	for {
		select {
		case <-stop:
			return
		default:
		}

		curRPS := cfg.RPS
		switch cfg.Pattern {
		case "step":
			if int(time.Since(start)/cfg.Period)%2 == 1 {
				curRPS = cfg.Peak
			}
		case "sine":
			x := float64(time.Since(start)%cfg.Period) / float64(cfg.Period)
			curRPS = int(float64(cfg.RPS) + float64(cfg.Peak-cfg.RPS)*0.5*(1+math.Sin(2*math.Pi*x)))
		}

		if curRPS < 1 {
			curRPS = 1
		}

		interval := time.Second / time.Duration(curRPS)

		go func() {
			time.Sleep(time.Duration(rand.Intn(10)) * time.Millisecond)
			resp, err := client.Get(targetURL)
			if err != nil {
				atomic.AddUint64(&fail, 1)
				return
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				atomic.AddUint64(&ok, 1)
			} else {
				atomic.AddUint64(&fail, 1)
			}
		}()

		time.Sleep(interval)
	}
}
