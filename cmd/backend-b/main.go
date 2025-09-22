package main

import (
	"encoding/json"
	"log"
	"math/rand"
	"net/http"
	"os"
	"sync/atomic"
	"time"
)

var (
	throttleActive int32
	throttleEnd    int64
)

func main() {
	addr := ":9002"
	if v := os.Getenv("BACKEND_B_ADDR"); v != "" {
		addr = v
	}

	// запускаем горутину для случайных событий троттлинга
	go throttleEventLoop()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// базовая задержка
		base := 120 + rand.Intn(80)

		// проверяем активен ли троттлинг
		now := time.Now().Unix()
		if atomic.LoadInt32(&throttleActive) == 1 && now < atomic.LoadInt64(&throttleEnd) {
			// троттлинг активен - 20-80% запросов получают большую задержку
			if rand.Intn(100) < (20 + rand.Intn(60)) { // 20-80% вероятность
				base += 500 + rand.Intn(1000) // +500-1500ms дополнительной задержки
				log.Printf("backend-b: THROTTLING request +%dms", base-120-rand.Intn(80))
			}
		}

		time.Sleep(time.Duration(base) * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"service": "backend-b", "ts": time.Now().UnixNano()})
	})
	log.Printf("backend-b listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func throttleEventLoop() {
	for {
		// случайный интервал между событиями: 5-15 секунд
		interval := 5 + rand.Intn(11) // 5-15 секунд
		time.Sleep(time.Duration(interval) * time.Second)

		// случайная длительность троттлинга: 3-20 секунд
		duration := 3 + rand.Intn(18) // 3-20 секунд

		// активируем троттлинг
		atomic.StoreInt32(&throttleActive, 1)
		atomic.StoreInt64(&throttleEnd, time.Now().Unix()+int64(duration))

		log.Printf("backend-b: THROTTLING STARTED for %d seconds", duration)

		// ждем окончания троттлинга
		time.Sleep(time.Duration(duration) * time.Second)

		// деактивируем троттлинг
		atomic.StoreInt32(&throttleActive, 0)
		log.Printf("backend-b: THROTTLING ENDED")
	}
}
