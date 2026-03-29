package limiter

import (
	"context"
	"fmt"
	"time"

	"distributed-rate-limiter/internal/config"
	"distributed-rate-limiter/internal/storage"
)

type TokenBucket struct {
	pool    *storage.RedisPool
	breaker *storage.CircuitBreaker
}

func NewTokenBucket(pool *storage.RedisPool, breaker *storage.CircuitBreaker) *TokenBucket {
	return &TokenBucket{
		pool:    pool,
		breaker: breaker,
	}
}

func (tb *TokenBucket) Allow(ctx context.Context, key string, rule config.RuleConfig) (*Decision, error) {
	var decision *Decision

	err := tb.breaker.Execute(ctx, func(execCtx context.Context) error {
		now := time.Now().UnixMilli()
		prefixedKey := fmt.Sprintf("drl:tb:%s", key)

		result, err := tb.pool.EvalScript(execCtx, key, tokenBucketScript,
			[]string{prefixedKey},
			rule.Capacity,
			rule.Rate,
			now,
			1,
		).Int64Slice()

		if err != nil {
			return fmt.Errorf("token bucket script execution: %w", err)
		}

		if len(result) < 4 {
			return fmt.Errorf("malformed script response, expected 4 values got %d", len(result))
		}

		decision = &Decision{
			Allowed:    result[0] == 1,
			Remaining:  result[1],
			Limit:      result[2],
			RetryAfter: time.Duration(result[3]) * time.Millisecond,
			ResetAt:    time.Now().Add(time.Duration(float64(time.Second) * float64(rule.Capacity) / rule.Rate)),
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	return decision, nil
}

func (tb *TokenBucket) Name() string {
	return "token_bucket"
}
