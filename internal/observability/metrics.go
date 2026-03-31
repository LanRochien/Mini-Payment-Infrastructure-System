package observability

import (
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	registerOnce    sync.Once
	requestTotal    *prometheus.CounterVec
	requestLatency  *prometheus.HistogramVec
	outboxDeadTotal prometheus.Counter
)

func ensureMetrics() {
	registerOnce.Do(func() {
		requestTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "minifinance_http_requests_total",
			Help: "Total HTTP requests by method, path and status.",
		}, []string{"method", "path", "status"})
		requestLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "minifinance_http_request_duration_seconds",
			Help:    "HTTP request duration in seconds.",
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5},
		}, []string{"method", "path"})
		outboxDeadTotal = prometheus.NewCounter(prometheus.CounterOpts{
			Name: "minifinance_outbox_dead_total",
			Help: "Total dead-lettered outbox messages.",
		})
		prometheus.MustRegister(requestTotal, requestLatency, outboxDeadTotal)
	})
}

func ObserveHTTPRequest(method string, path string, statusCode int, duration time.Duration) {
	ensureMetrics()
	requestTotal.WithLabelValues(method, path, strconv.Itoa(statusCode)).Inc()
	requestLatency.WithLabelValues(method, path).Observe(duration.Seconds())
}

func IncOutboxDead() {
	ensureMetrics()
	outboxDeadTotal.Inc()
}
