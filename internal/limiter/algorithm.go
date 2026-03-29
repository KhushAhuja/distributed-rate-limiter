package limiter

import (
	"context"
	"time"

	"distributed-rate-limiter/internal/config"
)

type Decision struct {
	Allowed    bool
	Remaining  int64
	Limit      int64
	RetryAfter time.Duration
	ResetAt    time.Time
}

type Algorithm interface {
	Allow(ctx context.Context, key string, rule config.RuleConfig) (*Decision, error)
	Name() string
}
