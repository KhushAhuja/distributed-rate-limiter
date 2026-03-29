package limiter

import (
	"context"
	"fmt"
	"path"
	"time"

	"github.com/rs/zerolog"

	"distributed-rate-limiter/internal/config"
	"distributed-rate-limiter/internal/metrics"
	"distributed-rate-limiter/internal/storage"
)

type Engine struct {
	algorithm   Algorithm
	rules       []config.RuleConfig
	defaultRule config.RuleConfig
	metrics     *metrics.Collector
	logger      zerolog.Logger
}

func NewEngine(cfg config.RateLimiterConfig, pool *storage.RedisPool, breaker *storage.CircuitBreaker, m *metrics.Collector, logger zerolog.Logger) (*Engine, error) {
	var algo Algorithm

	switch cfg.Algorithm {
	case "token_bucket":
		algo = NewTokenBucket(pool, breaker)
	case "sliding_window":
		algo = NewSlidingWindow(pool, breaker)
	default:
		return nil, fmt.Errorf("unsupported algorithm: %s", cfg.Algorithm)
	}

	return &Engine{
		algorithm:   algo,
		rules:       cfg.Rules,
		defaultRule: cfg.DefaultRule,
		metrics:     m,
		logger:      logger.With().Str("component", "engine").Str("algorithm", cfg.Algorithm).Logger(),
	}, nil
}

func (e *Engine) Evaluate(ctx context.Context, key string, requestPath string) (*Decision, error) {
	rule := e.resolveRule(requestPath)
	start := time.Now()

	decision, err := e.algorithm.Allow(ctx, key, rule)
	elapsed := time.Since(start)

	if err != nil {
		e.metrics.RecordEvaluation(e.algorithm.Name(), false, elapsed)
		e.logger.Error().Err(err).
			Str("key", key).
			Str("path", requestPath).
			Str("rule", rule.Name).
			Dur("latency", elapsed).
			Msg("evaluation failed")
		return nil, err
	}

	e.metrics.RecordEvaluation(e.algorithm.Name(), decision.Allowed, elapsed)

	e.logger.Debug().
		Str("key", key).
		Str("path", requestPath).
		Str("rule", rule.Name).
		Bool("allowed", decision.Allowed).
		Int64("remaining", decision.Remaining).
		Int64("limit", decision.Limit).
		Dur("latency", elapsed).
		Msg("evaluated")

	return decision, nil
}

func (e *Engine) resolveRule(requestPath string) config.RuleConfig {
	for _, rule := range e.rules {
		matched, err := path.Match(rule.Pattern, requestPath)
		if err != nil {
			continue
		}
		if matched {
			return rule
		}
	}
	return e.defaultRule
}

func (e *Engine) Algorithm() string {
	return e.algorithm.Name()
}
