package healthcheck

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"distributed-rate-limiter/internal/storage"
)

type Status string

const (
	StatusHealthy   Status = "healthy"
	StatusDegraded  Status = "degraded"
	StatusUnhealthy Status = "unhealthy"
)

type Response struct {
	Status    Status           `json:"status"`
	Timestamp string           `json:"timestamp"`
	Uptime    string           `json:"uptime"`
	System    SystemInfo       `json:"system"`
	Checks    map[string]Check `json:"checks"`
}

type SystemInfo struct {
	GoVersion    string  `json:"go_version"`
	NumGoroutine int     `json:"num_goroutine"`
	NumCPU       int     `json:"num_cpu"`
	MemAllocMB   float64 `json:"mem_alloc_mb"`
}

type Check struct {
	Status  Status `json:"status"`
	Latency string `json:"latency"`
	Message string `json:"message,omitempty"`
}

type Checker struct {
	pool      *storage.RedisPool
	logger    zerolog.Logger
	startTime time.Time
	mu        sync.RWMutex
	lastCheck *Response
}

func New(pool *storage.RedisPool, logger zerolog.Logger) *Checker {
	return &Checker{
		pool:      pool,
		logger:    logger.With().Str("component", "healthcheck").Logger(),
		startTime: time.Now(),
	}
}

func (h *Checker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	response := h.evaluate(r.Context())

	w.Header().Set("Content-Type", "application/json")

	switch response.Status {
	case StatusHealthy, StatusDegraded:
		w.WriteHeader(http.StatusOK)
	case StatusUnhealthy:
		w.WriteHeader(http.StatusServiceUnavailable)
	}

	json.NewEncoder(w).Encode(response)
}

func (h *Checker) evaluate(ctx context.Context) *Response {
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	response := &Response{
		Status:    StatusHealthy,
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Uptime:    time.Since(h.startTime).Truncate(time.Second).String(),
		System: SystemInfo{
			GoVersion:    runtime.Version(),
			NumGoroutine: runtime.NumGoroutine(),
			NumCPU:       runtime.NumCPU(),
			MemAllocMB:   float64(memStats.Alloc) / 1024 / 1024,
		},
		Checks: make(map[string]Check),
	}

	redisCheck := h.probeRedis(ctx)
	response.Checks["redis"] = redisCheck

	if redisCheck.Status == StatusUnhealthy {
		response.Status = StatusUnhealthy
	} else if redisCheck.Status == StatusDegraded {
		response.Status = StatusDegraded
	}

	h.mu.Lock()
	h.lastCheck = response
	h.mu.Unlock()

	return response
}

func (h *Checker) probeRedis(ctx context.Context) Check {
	start := time.Now()
	err := h.pool.Ping(ctx)
	latency := time.Since(start)

	if err != nil {
		return Check{
			Status:  StatusUnhealthy,
			Latency: latency.String(),
			Message: err.Error(),
		}
	}

	status := StatusHealthy
	if latency > 100*time.Millisecond {
		status = StatusDegraded
	}

	return Check{
		Status:  status,
		Latency: latency.String(),
	}
}

func (h *Checker) IsHealthy() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	if h.lastCheck == nil {
		return true
	}

	return h.lastCheck.Status != StatusUnhealthy
}
