package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"distributed-rate-limiter/internal/config"
)

type Collector struct {
	requestsTotal       *prometheus.CounterVec
	requestsAllowed     *prometheus.CounterVec
	requestsRejected    *prometheus.CounterVec
	evaluationDuration  *prometheus.HistogramVec
	activeConnections   prometheus.Gauge
	redisLatency        *prometheus.HistogramVec
	circuitBreakerTrips prometheus.Counter
	enabled             bool
}

func NewCollector(cfg config.MetricsConfig) *Collector {
	if !cfg.Enabled {
		return &Collector{enabled: false}
	}

	return &Collector{
		enabled: true,

		requestsTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: cfg.Namespace,
				Name:      "requests_total",
			},
			[]string{"algorithm"},
		),

		requestsAllowed: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: cfg.Namespace,
				Name:      "requests_allowed_total",
			},
			[]string{"algorithm"},
		),

		requestsRejected: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: cfg.Namespace,
				Name:      "requests_rejected_total",
			},
			[]string{"algorithm"},
		),

		evaluationDuration: promauto.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: cfg.Namespace,
				Name:      "evaluation_duration_seconds",
				Buckets:   []float64{0.0001, 0.00025, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1},
			},
			[]string{"algorithm"},
		),

		activeConnections: promauto.NewGauge(
			prometheus.GaugeOpts{
				Namespace: cfg.Namespace,
				Name:      "active_connections",
			},
		),

		redisLatency: promauto.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: cfg.Namespace,
				Name:      "redis_operation_duration_seconds",
				Buckets:   prometheus.DefBuckets,
			},
			[]string{"operation"},
		),

		circuitBreakerTrips: promauto.NewCounter(
			prometheus.CounterOpts{
				Namespace: cfg.Namespace,
				Name:      "circuit_breaker_trips_total",
			},
		),
	}
}

func (c *Collector) RecordEvaluation(algorithm string, allowed bool, duration time.Duration) {
	if !c.enabled {
		return
	}

	c.requestsTotal.WithLabelValues(algorithm).Inc()
	c.evaluationDuration.WithLabelValues(algorithm).Observe(duration.Seconds())

	if allowed {
		c.requestsAllowed.WithLabelValues(algorithm).Inc()
	} else {
		c.requestsRejected.WithLabelValues(algorithm).Inc()
	}
}

func (c *Collector) RecordRedisLatency(operation string, duration time.Duration) {
	if !c.enabled {
		return
	}
	c.redisLatency.WithLabelValues(operation).Observe(duration.Seconds())
}

func (c *Collector) RecordCircuitBreakerTrip() {
	if !c.enabled {
		return
	}
	c.circuitBreakerTrips.Inc()
}

func (c *Collector) IncrementConnections() {
	if !c.enabled {
		return
	}
	c.activeConnections.Inc()
}

func (c *Collector) DecrementConnections() {
	if !c.enabled {
		return
	}
	c.activeConnections.Dec()
}
