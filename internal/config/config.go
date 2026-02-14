// Package config содержит структуры и валидацию конфигурации балансировщика.
package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

const MaxServers = 12

// Config — корневая структура конфигурации.
type Config struct {
	Servers    []ServerConfig    `yaml:"servers"`
	Proxy      ProxyConfig       `yaml:"proxy"`
	Analyzer   AnalyzerConfig    `yaml:"analyzer"`
	Controller ControllerConfig  `yaml:"controller"`
	LoadGen    LoadGenConfig     `yaml:"loadgen"`
}

// ServerConfig описывает один тестовый backend-сервер.
type ServerConfig struct {
	Name     string         `yaml:"name"`
	Port     int            `yaml:"port"`
	Latency  LatencyConfig  `yaml:"latency"`
	Throttle ThrottleConfig `yaml:"throttle"`
}

// LatencyConfig — диапазон базовой задержки сервера.
type LatencyConfig struct {
	MinMs int `yaml:"min_ms"`
	MaxMs int `yaml:"max_ms"`
}

// ThrottleConfig — параметры троттлинга сервера.
type ThrottleConfig struct {
	Enabled        bool `yaml:"enabled"`
	IntervalSec    int  `yaml:"interval_sec"`    // интервал между событиями троттлинга
	DurationSec    int  `yaml:"duration_sec"`    // длительность одного события
	ExtraLatencyMs int  `yaml:"extra_latency_ms"` // дополнительная задержка при троттлинге
	ChancePct      int  `yaml:"chance_pct"`      // вероятность троттлинга запроса (0-100)
}

// ProxyConfig — настройки прокси-балансировщика.
type ProxyConfig struct {
	Port int `yaml:"port"`
}

// AnalyzerConfig — настройки анализатора.
type AnalyzerConfig struct {
	Port             int              `yaml:"port"`
	ThompsonSampling ThompsonSampling `yaml:"thompson_sampling"`
}

// ThompsonSampling — параметры алгоритма Thompson Sampling.
type ThompsonSampling struct {
	Decay              float64 `yaml:"decay"`
	LatencyThresholdMs float64 `yaml:"latency_threshold_ms"`
	MinWeight          float64 `yaml:"min_weight"`
}

// ControllerConfig — настройки контроллера.
type ControllerConfig struct {
	Interval time.Duration `yaml:"interval"`
}

// LoadGenConfig — настройки генератора нагрузки.
type LoadGenConfig struct {
	RPS     int           `yaml:"rps"`
	Peak    int           `yaml:"peak"`
	Pattern string        `yaml:"pattern"`
	Period  time.Duration `yaml:"period"`
}

// Load читает и валидирует конфигурацию из YAML файла.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config file: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}

	return &cfg, nil
}

// Validate проверяет корректность конфигурации.
func (c *Config) Validate() error {
	// --- Servers ---
	if len(c.Servers) == 0 {
		return fmt.Errorf("servers: at least 1 server required")
	}
	if len(c.Servers) > MaxServers {
		return fmt.Errorf("servers: maximum %d servers allowed, got %d", MaxServers, len(c.Servers))
	}

	usedPorts := map[int]string{}
	usedNames := map[string]bool{}

	for i, s := range c.Servers {
		if s.Name == "" {
			return fmt.Errorf("servers[%d]: name is required", i)
		}
		if usedNames[s.Name] {
			return fmt.Errorf("servers[%d]: duplicate name %q", i, s.Name)
		}
		usedNames[s.Name] = true

		if s.Port <= 0 || s.Port > 65535 {
			return fmt.Errorf("servers[%d] %q: port must be 1-65535, got %d", i, s.Name, s.Port)
		}
		if prev, ok := usedPorts[s.Port]; ok {
			return fmt.Errorf("servers[%d] %q: port %d already used by %q", i, s.Name, s.Port, prev)
		}
		usedPorts[s.Port] = s.Name

		if s.Latency.MinMs <= 0 {
			return fmt.Errorf("servers[%d] %q: latency.min_ms must be > 0", i, s.Name)
		}
		if s.Latency.MaxMs < s.Latency.MinMs {
			return fmt.Errorf("servers[%d] %q: latency.max_ms (%d) must be >= min_ms (%d)", i, s.Name, s.Latency.MaxMs, s.Latency.MinMs)
		}

		if s.Throttle.Enabled {
			if s.Throttle.IntervalSec <= 0 {
				return fmt.Errorf("servers[%d] %q: throttle.interval_sec must be > 0", i, s.Name)
			}
			if s.Throttle.DurationSec <= 0 {
				return fmt.Errorf("servers[%d] %q: throttle.duration_sec must be > 0", i, s.Name)
			}
			if s.Throttle.ExtraLatencyMs <= 0 {
				return fmt.Errorf("servers[%d] %q: throttle.extra_latency_ms must be > 0", i, s.Name)
			}
			if s.Throttle.ChancePct < 0 || s.Throttle.ChancePct > 100 {
				return fmt.Errorf("servers[%d] %q: throttle.chance_pct must be 0-100, got %d", i, s.Name, s.Throttle.ChancePct)
			}
		}
	}

	// --- Proxy ---
	if c.Proxy.Port <= 0 || c.Proxy.Port > 65535 {
		return fmt.Errorf("proxy.port must be 1-65535, got %d", c.Proxy.Port)
	}
	if prev, ok := usedPorts[c.Proxy.Port]; ok {
		return fmt.Errorf("proxy.port %d already used by %q", c.Proxy.Port, prev)
	}
	usedPorts[c.Proxy.Port] = "proxy"

	// --- Analyzer ---
	if c.Analyzer.Port <= 0 || c.Analyzer.Port > 65535 {
		return fmt.Errorf("analyzer.port must be 1-65535, got %d", c.Analyzer.Port)
	}
	if prev, ok := usedPorts[c.Analyzer.Port]; ok {
		return fmt.Errorf("analyzer.port %d already used by %q", c.Analyzer.Port, prev)
	}

	ts := c.Analyzer.ThompsonSampling
	if ts.Decay <= 0 || ts.Decay > 1 {
		return fmt.Errorf("analyzer.thompson_sampling.decay must be in (0, 1], got %f", ts.Decay)
	}
	if ts.LatencyThresholdMs <= 0 {
		return fmt.Errorf("analyzer.thompson_sampling.latency_threshold_ms must be > 0")
	}
	if ts.MinWeight < 0 || ts.MinWeight >= 1 {
		return fmt.Errorf("analyzer.thompson_sampling.min_weight must be in [0, 1), got %f", ts.MinWeight)
	}

	// --- Controller ---
	if c.Controller.Interval <= 0 {
		return fmt.Errorf("controller.interval must be > 0")
	}

	// --- LoadGen ---
	if c.LoadGen.RPS <= 0 {
		return fmt.Errorf("loadgen.rps must be > 0")
	}
	if c.LoadGen.Peak < c.LoadGen.RPS {
		return fmt.Errorf("loadgen.peak (%d) must be >= rps (%d)", c.LoadGen.Peak, c.LoadGen.RPS)
	}
	switch c.LoadGen.Pattern {
	case "const", "step", "sine":
	default:
		return fmt.Errorf("loadgen.pattern must be one of: const, step, sine; got %q", c.LoadGen.Pattern)
	}
	if c.LoadGen.Period <= 0 {
		return fmt.Errorf("loadgen.period must be > 0")
	}

	return nil
}
