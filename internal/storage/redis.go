package storage

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"

	"distributed-rate-limiter/internal/config"
	"distributed-rate-limiter/pkg/consistent"
)

type RedisPool struct {
	clients []*redis.Client
	ring    *consistent.HashRing
	mu      sync.RWMutex
	logger  zerolog.Logger
	cfg     config.RedisConfig
}

func NewRedisPool(cfg config.RedisConfig, logger zerolog.Logger) (*RedisPool, error) {
	pool := &RedisPool{
		clients: make([]*redis.Client, 0, len(cfg.Addresses)),
		logger:  logger.With().Str("component", "redis_pool").Logger(),
		cfg:     cfg,
	}

	nodes := make([]string, 0, len(cfg.Addresses))

	for _, addr := range cfg.Addresses {
		client := redis.NewClient(&redis.Options{
			Addr:         addr,
			Password:     cfg.Password,
			DB:           cfg.DB,
			PoolSize:     cfg.PoolSize / len(cfg.Addresses),
			MinIdleConns: cfg.MinIdleConns / len(cfg.Addresses),
			DialTimeout:  cfg.DialTimeout,
			ReadTimeout:  cfg.ReadTimeout,
			WriteTimeout: cfg.WriteTimeout,
			MaxRetries:   cfg.MaxRetries,
		})

		ctx, cancel := context.WithTimeout(context.Background(), cfg.DialTimeout)
		if err := client.Ping(ctx).Err(); err != nil {
			cancel()
			pool.closeAll()
			return nil, fmt.Errorf("redis connection failed at %s: %w", addr, err)
		}
		cancel()

		pool.clients = append(pool.clients, client)
		nodes = append(nodes, addr)
	}

	pool.ring = consistent.NewHashRing(150, nodes)

	pool.logger.Info().
		Int("node_count", len(cfg.Addresses)).
		Int("pool_size_per_node", cfg.PoolSize/len(cfg.Addresses)).
		Msg("redis pool initialized")

	return pool, nil
}

func (p *RedisPool) GetClient(key string) *redis.Client {
	p.mu.RLock()
	defer p.mu.RUnlock()

	if len(p.clients) == 1 {
		return p.clients[0]
	}

	node := p.ring.GetNode(key)
	for i, addr := range p.cfg.Addresses {
		if addr == node {
			return p.clients[i]
		}
	}

	return p.clients[0]
}

func (p *RedisPool) EvalScript(ctx context.Context, key string, script *redis.Script, keys []string, args ...interface{}) *redis.Cmd {
	client := p.GetClient(key)
	return script.Run(ctx, client, keys, args...)
}

func (p *RedisPool) Ping(ctx context.Context) error {
	p.mu.RLock()
	defer p.mu.RUnlock()

	for _, client := range p.clients {
		if err := client.Ping(ctx).Err(); err != nil {
			return err
		}
	}
	return nil
}

func (p *RedisPool) PoolStats() map[string]*redis.PoolStats {
	p.mu.RLock()
	defer p.mu.RUnlock()

	stats := make(map[string]*redis.PoolStats)
	for i, client := range p.clients {
		stats[p.cfg.Addresses[i]] = client.PoolStats()
	}
	return stats
}

func (p *RedisPool) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closeAll()
}

func (p *RedisPool) closeAll() error {
	var lastErr error
	for _, client := range p.clients {
		if err := client.Close(); err != nil {
			lastErr = err
		}
	}
	return lastErr
}

type DistributedLock struct {
	client *redis.Client
	key    string
	value  string
	ttl    time.Duration
}

func (p *RedisPool) AcquireLock(ctx context.Context, key string, ttl time.Duration) (*DistributedLock, error) {
	client := p.GetClient(key)
	lockKey := fmt.Sprintf("drl:lock:%s", key)

	h := sha256.Sum256([]byte(key))
	lockValue := fmt.Sprintf("%x:%d", h[:8], time.Now().UnixNano())

	acquired, err := client.SetNX(ctx, lockKey, lockValue, ttl).Result()
	if err != nil {
		return nil, fmt.Errorf("acquiring distributed lock: %w", err)
	}

	if !acquired {
		return nil, fmt.Errorf("lock contention on key: %s", key)
	}

	return &DistributedLock{
		client: client,
		key:    lockKey,
		value:  lockValue,
		ttl:    ttl,
	}, nil
}

var releaseLockScript = redis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
	return redis.call("del", KEYS[1])
else
	return 0
end
`)

func (l *DistributedLock) Release(ctx context.Context) error {
	result, err := releaseLockScript.Run(ctx, l.client, []string{l.key}, l.value).Int64()
	if err != nil {
		return fmt.Errorf("releasing distributed lock: %w", err)
	}
	if result == 0 {
		return fmt.Errorf("lock expired or stolen for key: %s", l.key)
	}
	return nil
}
