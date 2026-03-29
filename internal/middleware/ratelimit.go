package middleware

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/rs/zerolog"

	"distributed-rate-limiter/internal/keyextractor"
	"distributed-rate-limiter/internal/limiter"
	"distributed-rate-limiter/internal/storage"
)

type rateLimitPayload struct {
	Error      string `json:"error"`
	RetryAfter int64  `json:"retry_after_ms,omitempty"`
	Limit      int64  `json:"limit"`
	Remaining  int64  `json:"remaining"`
}

type RateLimitMiddleware struct {
	engine    *limiter.Engine
	extractor *keyextractor.Extractor
	logger    zerolog.Logger
}

func NewRateLimit(engine *limiter.Engine, extractor *keyextractor.Extractor, logger zerolog.Logger) *RateLimitMiddleware {
	return &RateLimitMiddleware{
		engine:    engine,
		extractor: extractor,
		logger:    logger.With().Str("component", "middleware.ratelimit").Logger(),
	}
}

func (m *RateLimitMiddleware) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := m.extractor.Extract(r)

		decision, err := m.engine.Evaluate(r.Context(), key, r.URL.Path)
		if err != nil {
			if _, ok := err.(*storage.CircuitOpenError); ok {
				m.logger.Warn().Str("key", key).Msg("circuit open, failing open")
				next.ServeHTTP(w, r)
				return
			}
			m.logger.Error().Err(err).Str("key", key).Msg("evaluation error, failing open")
			next.ServeHTTP(w, r)
			return
		}

		w.Header().Set("X-RateLimit-Limit", strconv.FormatInt(decision.Limit, 10))
		w.Header().Set("X-RateLimit-Remaining", strconv.FormatInt(decision.Remaining, 10))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(decision.ResetAt.Unix(), 10))

		if !decision.Allowed {
			retrySeconds := fmt.Sprintf("%.0f", decision.RetryAfter.Seconds())
			w.Header().Set("Retry-After", retrySeconds)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)

			json.NewEncoder(w).Encode(rateLimitPayload{
				Error:      "rate limit exceeded",
				RetryAfter: decision.RetryAfter.Milliseconds(),
				Limit:      decision.Limit,
				Remaining:  decision.Remaining,
			})
			return
		}

		next.ServeHTTP(w, r)
	})
}
