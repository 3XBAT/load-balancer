package gateway

import (
	"github.com/prometheus/client_golang/prometheus"
)

var (
	metricProxyRequests = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "gateway_proxy_requests_total",
			Help: "Total proxied requests",
		},
		[]string{"target", "code"},
	)

	metricProxyLatency = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "gateway_proxy_latency_ms",
			Help:    "Latency of proxied requests in milliseconds",
			Buckets: []float64{5, 10, 20, 50, 100, 200, 300, 500, 750, 1000, 2000},
		},
		[]string{"target"},
	)

	metricWeight = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "gateway_backend_weight",
			Help: "Current weight applied to backend",
		},
		[]string{"target"},
	)

	metricWeightPercent = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "gateway_backend_weight_percent",
			Help: "Normalized weight percent per backend",
		},
		[]string{"target"},
	)

	metricTrafficSharePercent = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "gateway_traffic_share_percent",
			Help: "Observed traffic share percent per backend (cumulative)",
		},
		[]string{"target"},
	)
)

func init() {
	prometheus.MustRegister(metricProxyRequests)
	prometheus.MustRegister(metricProxyLatency)
	prometheus.MustRegister(metricWeight)
	prometheus.MustRegister(metricWeightPercent)
	prometheus.MustRegister(metricTrafficSharePercent)
}
