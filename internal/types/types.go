package types

type ServiceID string

type MetricSample struct {
	Service   ServiceID `json:"service"`
	RPS       float64   `json:"rps"`
	LatencyMs float64   `json:"latency_ms"`
	UnixSec   int64     `json:"unix_sec"`
}

type Prediction struct {
	ServiceWeights map[string]float64 `json:"serviceWeights"`
}

type WeightsUpdate struct {
	ServiceWeights map[string]float64 `json:"serviceWeights"`
}

type BackendTarget struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}
