package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/zerolog"

	"distributed-rate-limiter/internal/config"
	"distributed-rate-limiter/internal/healthcheck"
	"distributed-rate-limiter/internal/keyextractor"
	"distributed-rate-limiter/internal/limiter"
	"distributed-rate-limiter/internal/metrics"
	"distributed-rate-limiter/internal/middleware"
)

type Server struct {
	httpServer *http.Server
	engine     *limiter.Engine
	health     *healthcheck.Checker
	metrics    *metrics.Collector
	logger     zerolog.Logger
}

func New(cfg config.ServerConfig, rlCfg config.RateLimiterConfig, engine *limiter.Engine, health *healthcheck.Checker, mc *metrics.Collector, logger zerolog.Logger) *Server {
	s := &Server{
		engine:  engine,
		health:  health,
		metrics: mc,
		logger:  logger.With().Str("component", "server").Logger(),
	}

	mux := http.NewServeMux()

	extractor := keyextractor.New(rlCfg.KeyStrategy, rlCfg.KeyHeader)

	recoveryMw := middleware.NewRecovery(logger)
	loggingMw := middleware.NewLogging(logger)
	rateLimitMw := middleware.NewRateLimit(engine, extractor, logger)

	publicChain := middleware.NewChain(
		recoveryMw.Handler,
		loggingMw.Handler,
		rateLimitMw.Handler,
	)

	internalChain := middleware.NewChain(
		recoveryMw.Handler,
	)

	mux.Handle("/api/v1/resource", publicChain.ThenFunc(s.handleResource))
	mux.Handle("/api/v1/search", publicChain.ThenFunc(s.handleSearch))
	mux.Handle("/api/v1/submit", publicChain.ThenFunc(s.handleSubmit))
	mux.Handle("/api/v2/resource", publicChain.ThenFunc(s.handleResourceV2))

	mux.Handle("/health", internalChain.Then(health))
	mux.Handle("/ready", internalChain.ThenFunc(s.handleReady))
	mux.Handle("/metrics", internalChain.Then(promhttp.Handler()))
	mux.Handle("/info", internalChain.ThenFunc(s.handleInfo))

	s.httpServer = &http.Server{
		Addr:         fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
		Handler:      mux,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}

	return s
}

func (s *Server) Start() error {
	return s.httpServer.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) handleResource(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":         "res_2f8a1b3c",
		"type":       "document",
		"attributes": map[string]string{"title": "Rate Limited Resource", "version": "1.0"},
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	query := r.URL.Query().Get("q")
	s.writeJSON(w, http.StatusOK, map[string]interface{}{
		"query":   query,
		"results": []map[string]string{},
		"total":   0,
		"took_ms": 12,
	})
}

func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]interface{}{
		"status":  "accepted",
		"task_id": fmt.Sprintf("task_%d", time.Now().UnixNano()),
	})
}

func (s *Server) handleResourceV2(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]interface{}{
		"version": "2.0",
		"data": map[string]interface{}{
			"id":   "res_v2_8c3d1a2b",
			"type": "enhanced_document",
			"meta": map[string]int{"views": 1024, "likes": 256},
		},
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if !s.health.IsHealthy() {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]interface{}{
		"service":   "distributed-rate-limiter",
		"algorithm": s.engine.Algorithm(),
		"version":   "1.0.0",
	})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(payload)
}
