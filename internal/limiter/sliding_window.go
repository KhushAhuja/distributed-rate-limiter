package limiter

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"distributed-rate-limiter/internal/config"
	"distributed-rate-limiter/internal/storage"
)

type SlidingWindow struct {
	pool    *storage.RedisPool
	breaker *storage.CircuitBreaker
}

func NewSlidingWindow(pool *storage.RedisPool, breaker *storage.CircuitBreaker) *SlidingWindow {
	return &SlidingWindow{
		pool:    pool,
		breaker: breaker,
	}
}

func (sw *SlidingWindow) Allow(ctx context.Context, key string, rule config.RuleConfig) (*Decision, error) {
	var decision *Decision

	err := sw.breaker.Execute(ctx, func(execCtx context.Context) error {
		now := time.Now().UnixMilli()
		memberID := uuid.New().String()
		prefixedKey := fmt.Sprintf("drl:sw:%s", key)

		result, err := sw.pool.EvalScript(execCtx, key, slidingWindowScript,
			[]string{prefixedKey},
			rule.Window.Milliseconds(),
			rule.Capacity,
			now,
			memberID,
		).Int64Slice()

		if err != nil {
			return fmt.Errorf("sliding window script execution: %w", err)
		}

		if len(result) < 4 {
			return fmt.Errorf("malformed script response, expected 4 values got %d", len(result))
		}

		decision = &Decision{
			Allowed:    result[0] == 1,
			Remaining:  result[1],
			Limit:      result[2],
			RetryAfter: time.Duration(result[3]) * time.Millisecond,
			ResetAt:    time.Now().Add(rule.Window),
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	return decision, nil
}

func (sw *SlidingWindow) Name() string {
	return "sliding_window"
}
