package controller

import "github.com/prometheus/client_golang/prometheus"

var (
	metricApplyTotal = prometheus.NewCounter(
		prometheus.CounterOpts{Name: "controller_apply_total", Help: "Number of weight applications"},
	)
	metricApplyErrors = prometheus.NewCounter(
		prometheus.CounterOpts{Name: "controller_apply_errors_total", Help: "Number of failures applying weights"},
	)
	metricAppliedWeight = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "controller_applied_weight", Help: "Weights applied by controller"},
		[]string{"target"},
	)
)

func init() {
	prometheus.MustRegister(metricApplyTotal)
	prometheus.MustRegister(metricApplyErrors)
	prometheus.MustRegister(metricAppliedWeight)
}
