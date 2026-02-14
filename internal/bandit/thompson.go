// Package bandit реализует алгоритмы Multi-Armed Bandit для балансировки нагрузки.
package bandit

import (
	"math"
	"sync"
	"time"

	"gonum.org/v1/gonum/stat/distuv"
)

// ThompsonSampler реализует Thompson Sampling для выбора backend сервисов.
// Каждый сервис моделируется как "рука бандита" с Beta-распределением.
type ThompsonSampler struct {
	mu   sync.RWMutex
	arms map[string]*BetaArm
	cfg  Config
}

// Config содержит настройки Thompson Sampling.
type Config struct {
	// Decay - коэффициент затухания для забывания старых данных (0.99 = медленное забывание)
	Decay float64
	// LatencyThreshold - порог latency в мс для определения "успеха"
	LatencyThreshold float64
	// MinWeight - минимальный вес для exploration
	MinWeight float64
	// PriorAlpha - начальное значение Alpha (prior)
	PriorAlpha float64
	// PriorBeta - начальное значение Beta (prior)
	PriorBeta float64
}

// DefaultConfig возвращает конфигурацию по умолчанию.
func DefaultConfig() Config {
	return Config{
		Decay:            0.995, // медленное затухание
		LatencyThreshold: 150.0, // 150ms как "хороший" запрос
		MinWeight:        0.05,  // минимум 5% трафика
		PriorAlpha:       1.0,   // uninformative prior
		PriorBeta:        1.0,
	}
}

// BetaArm представляет один backend сервис как "руку бандита".
type BetaArm struct {
	Name       string
	Alpha      float64   // количество "успехов" (низкая latency)
	Beta       float64   // количество "неудач" (высокая latency)
	LastUpdate time.Time // время последнего обновления

	// статистика для мониторинга
	TotalRequests int64
	TotalLatency  float64
	SuccessCount  int64
	FailureCount  int64
	LastLatency   float64
	MinLatency    float64
	MaxLatency    float64
}

// ArmStats содержит статистику для мониторинга и отладки.
type ArmStats struct {
	Name           string  `json:"name"`
	Alpha          float64 `json:"alpha"`
	Beta           float64 `json:"beta"`
	ExpectedReward float64 `json:"expected_reward"` // E[X] = α/(α+β)
	Uncertainty    float64 `json:"uncertainty"`     // σ = sqrt(αβ/((α+β)²(α+β+1)))
	SuccessRate    float64 `json:"success_rate"`    // успехи / всего
	AvgLatency     float64 `json:"avg_latency_ms"`
	MinLatency     float64 `json:"min_latency_ms"`
	MaxLatency     float64 `json:"max_latency_ms"`
	LastLatency    float64 `json:"last_latency_ms"`
	TotalRequests  int64   `json:"total_requests"`
}

// NewThompsonSampler создает новый Thompson Sampler с заданной конфигурацией.
func NewThompsonSampler(cfg Config) *ThompsonSampler {
	return &ThompsonSampler{
		arms: make(map[string]*BetaArm),
		cfg:  cfg,
	}
}

// RegisterArm регистрирует новый сервис (руку бандита).
func (ts *ThompsonSampler) RegisterArm(name string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	if _, exists := ts.arms[name]; !exists {
		ts.arms[name] = &BetaArm{
			Name:       name,
			Alpha:      ts.cfg.PriorAlpha,
			Beta:       ts.cfg.PriorBeta,
			LastUpdate: time.Now(),
			MinLatency: math.MaxFloat64,
		}
	}
}

// Update обновляет статистику сервиса после запроса.
func (ts *ThompsonSampler) Update(service string, latencyMs float64) {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	arm, exists := ts.arms[service]
	if !exists {
		arm = &BetaArm{
			Name:       service,
			Alpha:      ts.cfg.PriorAlpha,
			Beta:       ts.cfg.PriorBeta,
			MinLatency: math.MaxFloat64,
		}
		ts.arms[service] = arm
	}

	// Применяем decay (забываем старые данные)
	now := time.Now()
	elapsed := now.Sub(arm.LastUpdate).Seconds()
	if elapsed > 0 && ts.cfg.Decay < 1.0 {
		decayFactor := math.Pow(ts.cfg.Decay, elapsed)
		// Сохраняем prior, decay применяется только к накопленным данным
		arm.Alpha = ts.cfg.PriorAlpha + (arm.Alpha-ts.cfg.PriorAlpha)*decayFactor
		arm.Beta = ts.cfg.PriorBeta + (arm.Beta-ts.cfg.PriorBeta)*decayFactor
	}

	// Определяем успех/неудачу на основе latency
	if latencyMs <= ts.cfg.LatencyThreshold {
		// Успех - низкая latency
		arm.Alpha += 1.0
		arm.SuccessCount++
	} else {
		// Неудача - чем больше превышение порога, тем больше штраф
		penalty := 1.0 + math.Log1p((latencyMs-ts.cfg.LatencyThreshold)/ts.cfg.LatencyThreshold)
		arm.Beta += penalty
		arm.FailureCount++
	}

	// Обновляем статистику
	arm.TotalRequests++
	arm.TotalLatency += latencyMs
	arm.LastLatency = latencyMs
	arm.LastUpdate = now

	if latencyMs < arm.MinLatency {
		arm.MinLatency = latencyMs
	}
	if latencyMs > arm.MaxLatency {
		arm.MaxLatency = latencyMs
	}
}

// Sample возвращает сэмпл из Beta распределения для сервиса.
func (ts *ThompsonSampler) Sample(service string) float64 {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	arm, exists := ts.arms[service]
	if !exists {
		return ts.cfg.MinWeight
	}

	beta := distuv.Beta{
		Alpha: arm.Alpha,
		Beta:  arm.Beta,
	}

	sample := beta.Rand()

	// Гарантируем минимальный вес для exploration
	if sample < ts.cfg.MinWeight {
		sample = ts.cfg.MinWeight
	}

	return sample
}

// SampleWeights возвращает веса для всех зарегистрированных сервисов.
func (ts *ThompsonSampler) SampleWeights() map[string]float64 {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	weights := make(map[string]float64, len(ts.arms))

	for name, arm := range ts.arms {
		beta := distuv.Beta{
			Alpha: arm.Alpha,
			Beta:  arm.Beta,
		}

		sample := beta.Rand()

		// Гарантируем минимальный вес для exploration
		if sample < ts.cfg.MinWeight {
			sample = ts.cfg.MinWeight
		}

		weights[name] = sample
	}

	return weights
}

// GetExpectedWeights возвращает ожидаемые веса (без стохастичности).
// Используется для мониторинга и отладки.
func (ts *ThompsonSampler) GetExpectedWeights() map[string]float64 {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	weights := make(map[string]float64, len(ts.arms))

	for name, arm := range ts.arms {
		// E[Beta(α, β)] = α / (α + β)
		expected := arm.Alpha / (arm.Alpha + arm.Beta)
		if expected < ts.cfg.MinWeight {
			expected = ts.cfg.MinWeight
		}
		weights[name] = expected
	}

	return weights
}

// GetStats возвращает детальную статистику для всех сервисов.
func (ts *ThompsonSampler) GetStats() map[string]ArmStats {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	stats := make(map[string]ArmStats, len(ts.arms))

	for name, arm := range ts.arms {
		avgLatency := 0.0
		if arm.TotalRequests > 0 {
			avgLatency = arm.TotalLatency / float64(arm.TotalRequests)
		}

		successRate := 0.0
		if arm.TotalRequests > 0 {
			successRate = float64(arm.SuccessCount) / float64(arm.TotalRequests)
		}

		// E[Beta(α, β)] = α / (α + β)
		expectedReward := arm.Alpha / (arm.Alpha + arm.Beta)

		// Var[Beta(α, β)] = αβ / ((α+β)²(α+β+1))
		sumAB := arm.Alpha + arm.Beta
		variance := (arm.Alpha * arm.Beta) / (sumAB * sumAB * (sumAB + 1))
		uncertainty := math.Sqrt(variance)

		minLat := arm.MinLatency
		if minLat == math.MaxFloat64 {
			minLat = 0
		}

		stats[name] = ArmStats{
			Name:           name,
			Alpha:          arm.Alpha,
			Beta:           arm.Beta,
			ExpectedReward: expectedReward,
			Uncertainty:    uncertainty,
			SuccessRate:    successRate,
			AvgLatency:     avgLatency,
			MinLatency:     minLat,
			MaxLatency:     arm.MaxLatency,
			LastLatency:    arm.LastLatency,
			TotalRequests:  arm.TotalRequests,
		}
	}

	return stats
}

// GetArmStats возвращает статистику для конкретного сервиса.
func (ts *ThompsonSampler) GetArmStats(service string) (ArmStats, bool) {
	stats := ts.GetStats()
	stat, ok := stats[service]
	return stat, ok
}

// Reset сбрасывает все накопленные данные.
func (ts *ThompsonSampler) Reset() {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	for _, arm := range ts.arms {
		arm.Alpha = ts.cfg.PriorAlpha
		arm.Beta = ts.cfg.PriorBeta
		arm.TotalRequests = 0
		arm.TotalLatency = 0
		arm.SuccessCount = 0
		arm.FailureCount = 0
		arm.LastLatency = 0
		arm.MinLatency = math.MaxFloat64
		arm.MaxLatency = 0
		arm.LastUpdate = time.Now()
	}
}

// ArmCount возвращает количество зарегистрированных сервисов.
func (ts *ThompsonSampler) ArmCount() int {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return len(ts.arms)
}
