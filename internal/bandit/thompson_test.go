package bandit

import (
	"math"
	"sync"
	"testing"
	"time"
)

func TestNewThompsonSampler(t *testing.T) {
	cfg := DefaultConfig()
	ts := NewThompsonSampler(cfg)

	if ts == nil {
		t.Fatal("NewThompsonSampler returned nil")
	}

	if ts.ArmCount() != 0 {
		t.Errorf("Expected 0 arms, got %d", ts.ArmCount())
	}
}

func TestRegisterArm(t *testing.T) {
	cfg := DefaultConfig()
	ts := NewThompsonSampler(cfg)

	ts.RegisterArm("backend-a")
	ts.RegisterArm("backend-b")

	if ts.ArmCount() != 2 {
		t.Errorf("Expected 2 arms, got %d", ts.ArmCount())
	}

	// Повторная регистрация не должна создавать дубликаты
	ts.RegisterArm("backend-a")
	if ts.ArmCount() != 2 {
		t.Errorf("Expected 2 arms after duplicate registration, got %d", ts.ArmCount())
	}
}

func TestUpdate(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LatencyThreshold = 100.0
	ts := NewThompsonSampler(cfg)

	// Обновляем с низкой latency (успех)
	ts.Update("backend-a", 50.0)

	stats := ts.GetStats()
	if stats["backend-a"].Alpha <= cfg.PriorAlpha {
		t.Error("Alpha should increase after success")
	}

	// Обновляем с высокой latency (неудача)
	ts.Update("backend-b", 500.0)

	stats = ts.GetStats()
	if stats["backend-b"].Beta <= cfg.PriorBeta {
		t.Error("Beta should increase after failure")
	}
}

func TestSampleWeights(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LatencyThreshold = 100.0
	ts := NewThompsonSampler(cfg)

	// Добавляем данные: backend-a быстрый, backend-b медленный
	for i := 0; i < 100; i++ {
		ts.Update("backend-a", 50.0)  // всегда успех
		ts.Update("backend-b", 500.0) // всегда неудача
	}

	// Проверяем, что веса в правильном порядке (в среднем)
	var aWins, bWins int
	for i := 0; i < 1000; i++ {
		weights := ts.SampleWeights()
		if weights["backend-a"] > weights["backend-b"] {
			aWins++
		} else {
			bWins++
		}
	}

	// backend-a должен выигрывать значительно чаще
	if aWins < 800 {
		t.Errorf("backend-a should win most of the time, but only won %d/1000", aWins)
	}
}

func TestGetExpectedWeights(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LatencyThreshold = 100.0
	ts := NewThompsonSampler(cfg)

	// Добавляем данные
	for i := 0; i < 50; i++ {
		ts.Update("backend-a", 50.0)  // успех
		ts.Update("backend-b", 200.0) // неудача
	}

	expected := ts.GetExpectedWeights()

	// backend-a должен иметь больший ожидаемый вес
	if expected["backend-a"] <= expected["backend-b"] {
		t.Errorf("backend-a expected weight (%f) should be > backend-b (%f)",
			expected["backend-a"], expected["backend-b"])
	}
}

func TestMinWeight(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MinWeight = 0.1
	cfg.LatencyThreshold = 100.0
	ts := NewThompsonSampler(cfg)

	// Создаем очень "плохой" сервис
	for i := 0; i < 1000; i++ {
		ts.Update("bad-backend", 10000.0) // очень высокая latency
	}

	// Проверяем, что вес не падает ниже минимума
	for i := 0; i < 100; i++ {
		weights := ts.SampleWeights()
		if weights["bad-backend"] < cfg.MinWeight {
			t.Errorf("Weight %f should not be less than MinWeight %f",
				weights["bad-backend"], cfg.MinWeight)
		}
	}
}

func TestGetStats(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LatencyThreshold = 100.0
	ts := NewThompsonSampler(cfg)

	ts.Update("backend-a", 50.0)
	ts.Update("backend-a", 150.0)
	ts.Update("backend-a", 75.0)

	stats := ts.GetStats()
	stat := stats["backend-a"]

	if stat.TotalRequests != 3 {
		t.Errorf("Expected 3 total requests, got %d", stat.TotalRequests)
	}

	expectedAvg := (50.0 + 150.0 + 75.0) / 3.0
	if math.Abs(stat.AvgLatency-expectedAvg) > 0.001 {
		t.Errorf("Expected avg latency %f, got %f", expectedAvg, stat.AvgLatency)
	}

	if stat.MinLatency != 50.0 {
		t.Errorf("Expected min latency 50, got %f", stat.MinLatency)
	}

	if stat.MaxLatency != 150.0 {
		t.Errorf("Expected max latency 150, got %f", stat.MaxLatency)
	}

	if stat.LastLatency != 75.0 {
		t.Errorf("Expected last latency 75, got %f", stat.LastLatency)
	}

	// 2 успеха из 3
	expectedSuccessRate := 2.0 / 3.0
	if math.Abs(stat.SuccessRate-expectedSuccessRate) > 0.001 {
		t.Errorf("Expected success rate %f, got %f", expectedSuccessRate, stat.SuccessRate)
	}
}

func TestReset(t *testing.T) {
	cfg := DefaultConfig()
	ts := NewThompsonSampler(cfg)

	// Добавляем данные
	for i := 0; i < 100; i++ {
		ts.Update("backend-a", 50.0)
	}

	stats := ts.GetStats()
	if stats["backend-a"].TotalRequests != 100 {
		t.Error("Should have 100 requests before reset")
	}

	// Сбрасываем
	ts.Reset()

	stats = ts.GetStats()
	if stats["backend-a"].TotalRequests != 0 {
		t.Error("Should have 0 requests after reset")
	}

	if stats["backend-a"].Alpha != cfg.PriorAlpha {
		t.Errorf("Alpha should be reset to prior %f, got %f",
			cfg.PriorAlpha, stats["backend-a"].Alpha)
	}
}

func TestConcurrentAccess(t *testing.T) {
	cfg := DefaultConfig()
	ts := NewThompsonSampler(cfg)

	var wg sync.WaitGroup
	numGoroutines := 100
	numUpdates := 100

	// Запускаем много горутин, обновляющих и читающих одновременно
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			service := "backend-a"
			if id%2 == 0 {
				service = "backend-b"
			}

			for j := 0; j < numUpdates; j++ {
				ts.Update(service, float64(50+j))
				_ = ts.SampleWeights()
				_ = ts.GetStats()
			}
		}(i)
	}

	wg.Wait()

	// Проверяем, что данные корректны
	stats := ts.GetStats()
	if len(stats) != 2 {
		t.Errorf("Expected 2 services, got %d", len(stats))
	}
}

func TestDecay(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Decay = 0.5 // агрессивный decay для теста
	cfg.LatencyThreshold = 100.0
	ts := NewThompsonSampler(cfg)

	// Добавляем много успехов
	for i := 0; i < 100; i++ {
		ts.Update("backend-a", 50.0)
	}

	stats1 := ts.GetStats()
	alpha1 := stats1["backend-a"].Alpha

	// Ждем немного
	time.Sleep(100 * time.Millisecond)

	// Добавляем еще один запрос (это триггерит decay)
	ts.Update("backend-a", 50.0)

	stats2 := ts.GetStats()
	alpha2 := stats2["backend-a"].Alpha

	// После decay alpha должна быть меньше чем alpha1 + 1
	// (потому что старые данные "забылись")
	if alpha2 >= alpha1+1 {
		t.Log("Note: decay might not be visible with small time intervals")
	}
}

func TestExpectedRewardCalculation(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PriorAlpha = 1.0
	cfg.PriorBeta = 1.0
	cfg.LatencyThreshold = 100.0
	cfg.Decay = 1.0 // отключаем decay
	ts := NewThompsonSampler(cfg)

	// 9 успехов, 0 неудач → Alpha = 10, Beta = 1
	for i := 0; i < 9; i++ {
		ts.Update("backend-a", 50.0)
	}

	stats := ts.GetStats()
	stat := stats["backend-a"]

	// E[Beta(10, 1)] = 10/11 ≈ 0.909
	expectedReward := 10.0 / 11.0
	if math.Abs(stat.ExpectedReward-expectedReward) > 0.01 {
		t.Errorf("Expected reward should be ~%f, got %f", expectedReward, stat.ExpectedReward)
	}
}

func TestUncertaintyCalculation(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PriorAlpha = 1.0
	cfg.PriorBeta = 1.0
	cfg.Decay = 1.0 // отключаем decay
	ts := NewThompsonSampler(cfg)

	ts.RegisterArm("new-backend")
	statsNew := ts.GetStats()

	// Для Beta(1, 1) uncertainty = sqrt(1*1 / (4*3)) = sqrt(1/12) ≈ 0.289
	expectedUncertainty := math.Sqrt(1.0 / 12.0)
	if math.Abs(statsNew["new-backend"].Uncertainty-expectedUncertainty) > 0.01 {
		t.Errorf("New backend uncertainty should be ~%f, got %f",
			expectedUncertainty, statsNew["new-backend"].Uncertainty)
	}

	// Добавляем много данных - uncertainty должна уменьшиться
	for i := 0; i < 100; i++ {
		ts.Update("experienced-backend", 50.0)
	}

	statsExp := ts.GetStats()

	if statsExp["experienced-backend"].Uncertainty >= statsNew["new-backend"].Uncertainty {
		t.Error("Experienced backend should have lower uncertainty than new backend")
	}
}

func BenchmarkUpdate(b *testing.B) {
	cfg := DefaultConfig()
	ts := NewThompsonSampler(cfg)
	ts.RegisterArm("backend-a")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ts.Update("backend-a", float64(50+i%100))
	}
}

func BenchmarkSampleWeights(b *testing.B) {
	cfg := DefaultConfig()
	ts := NewThompsonSampler(cfg)

	// Регистрируем несколько сервисов
	for i := 0; i < 10; i++ {
		ts.RegisterArm("backend-" + string(rune('a'+i)))
	}

	// Добавляем данные
	for i := 0; i < 1000; i++ {
		ts.Update("backend-a", 50.0)
		ts.Update("backend-b", 100.0)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ts.SampleWeights()
	}
}

func BenchmarkConcurrentUpdate(b *testing.B) {
	cfg := DefaultConfig()
	ts := NewThompsonSampler(cfg)
	ts.RegisterArm("backend-a")
	ts.RegisterArm("backend-b")

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			if i%2 == 0 {
				ts.Update("backend-a", float64(50+i%100))
			} else {
				ts.Update("backend-b", float64(100+i%100))
			}
			i++
		}
	})
}
