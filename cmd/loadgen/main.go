package main

import (
	"flag"
	"io"
	"log"
	"math"
	"math/rand"
	"net/http"
	"sync/atomic"
	"time"
)

func main() {
	var target string
	var rps int
	var pattern string
	var peak int
	var period time.Duration
	flag.StringVar(&target, "target", "http://localhost:8080/", "Gateway URL")
	flag.IntVar(&rps, "rps", 50, "Base requests per second")
	flag.StringVar(&pattern, "pattern", "const", "Load pattern: const|step|sine")
	flag.IntVar(&peak, "peak", 150, "Peak RPS for step/sine patterns")
	flag.DurationVar(&period, "period", 60*time.Second, "Period for step/sine patterns")
	flag.Parse()

	log.Printf("loadgen → %s pattern=%s base=%d peak=%d period=%s", target, pattern, rps, peak, period)
	var ok, fail uint64
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	go func() {
		for range ticker.C {
			o := atomic.SwapUint64(&ok, 0)
			f := atomic.SwapUint64(&fail, 0)
			log.Printf("last 1s: ok=%d fail=%d", o, f)
		}
	}()
	client := &http.Client{Timeout: 2 * time.Second}
	start := time.Now()
	for {
		// dynamic RPS according to pattern
		curRPS := rps
		if pattern == "step" {
			if int(time.Since(start)/period)%2 == 1 {
				curRPS = peak
			}
		} else if pattern == "sine" {
			x := float64(time.Since(start)%period) / float64(period)
			curRPS = int(float64(rps) + (float64(peak-rps))*0.5*(1+math.Sin(2*math.Pi*x)))
		}
		if curRPS < 1 {
			curRPS = 1
		}
		interval := time.Second / time.Duration(curRPS)
		go func() {
			// jitter to avoid sync
			time.Sleep(time.Duration(rand.Intn(10)) * time.Millisecond)
			resp, err := client.Get(target)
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
