package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rs/zerolog"

	"distributed-rate-limiter/internal/config"
	"distributed-rate-limiter/internal/healthcheck"
	"distributed-rate-limiter/internal/limiter"
	"distributed-rate-limiter/internal/metrics"
	"distributed-rate-limiter/internal/server"
	"distributed-rate-limiter/internal/storage"
)

func main() {
	cfg, err := config.Load("config/config.yaml")
	if err != nil {
		fmt.Fprintf(os.Stderr, "configuration load failed: %v\n", err)
		os.Exit(1)
	}

	logger := initLogger(cfg.Logging)

	redisPool, err := storage.NewRedisPool(cfg.Redis, logger)
	if err != nil {
		logger.Fatal().Err(err).Msg("redis pool initialization failed")
	}
	defer redisPool.Close()

	breaker := storage.NewCircuitBreaker(cfg.CircuitBreaker, logger)
	metricsCollector := metrics.NewCollector(cfg.Metrics)

	breaker.SetStateChangeCallback(func(from, to storage.BreakerState) {
		if to == storage.StateOpen {
			metricsCollector.RecordCircuitBreakerTrip()
		}
	})

	engine, err := limiter.NewEngine(cfg.RateLimiter, redisPool, breaker, metricsCollector, logger)
	if err != nil {
		logger.Fatal().Err(err).Msg("rate limiter engine initialization failed")
	}

	healthChecker := healthcheck.New(redisPool, logger)

	srv := server.New(cfg.Server, cfg.RateLimiter, engine, healthChecker, metricsCollector, logger)

	errCh := make(chan error, 1)
	go func() {
		logger.Info().
			Str("host", cfg.Server.Host).
			Int("port", cfg.Server.Port).
			Str("algorithm", cfg.RateLimiter.Algorithm).
			Str("key_strategy", cfg.RateLimiter.KeyStrategy).
			Int("rule_count", len(cfg.RateLimiter.Rules)).
			Msg("starting http server")
		errCh <- srv.Start()
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-quit:
		logger.Info().Str("signal", sig.String()).Msg("shutdown signal received")
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			logger.Fatal().Err(err).Msg("server error")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		logger.Fatal().Err(err).Msg("graceful shutdown failed")
	}

	logger.Info().Msg("server stopped")
}

func initLogger(cfg config.LoggingConfig) zerolog.Logger {
	var level zerolog.Level

	switch cfg.Level {
	case "debug":
		level = zerolog.DebugLevel
	case "warn":
		level = zerolog.WarnLevel
	case "error":
		level = zerolog.ErrorLevel
	default:
		level = zerolog.InfoLevel
	}

	zerolog.SetGlobalLevel(level)
	zerolog.TimeFieldFormat = time.RFC3339Nano

	if cfg.Format == "console" {
		return zerolog.New(zerolog.ConsoleWriter{Out: os.Stdout}).
			With().Timestamp().Caller().Logger()
	}

	return zerolog.New(os.Stdout).With().Timestamp().Caller().Logger()
}
