package config

import (
	"fmt"
	"os"
	"regexp"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server         ServerConfig         `yaml:"server"`
	Redis          RedisConfig          `yaml:"redis"`
	RateLimiter    RateLimiterConfig    `yaml:"rate_limiter"`
	CircuitBreaker CircuitBreakerConfig `yaml:"circuit_breaker"`
	Metrics        MetricsConfig        `yaml:"metrics"`
	Logging        LoggingConfig        `yaml:"logging"`
}

type ServerConfig struct {
	Host            string        `yaml:"host"`
	Port            int           `yaml:"port"`
	ReadTimeout     time.Duration `yaml:"read_timeout"`
	WriteTimeout    time.Duration `yaml:"write_timeout"`
	IdleTimeout     time.Duration `yaml:"idle_timeout"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"`
}

type RedisConfig struct {
	Addresses    []string      `yaml:"addresses"`
	Password     string        `yaml:"password"`
	DB           int           `yaml:"db"`
	PoolSize     int           `yaml:"pool_size"`
	MinIdleConns int           `yaml:"min_idle_conns"`
	DialTimeout  time.Duration `yaml:"dial_timeout"`
	ReadTimeout  time.Duration `yaml:"read_timeout"`
	WriteTimeout time.Duration `yaml:"write_timeout"`
	MaxRetries   int           `yaml:"max_retries"`
}

type RateLimiterConfig struct {
	Algorithm   string       `yaml:"algorithm"`
	DefaultRule RuleConfig   `yaml:"default_rule"`
	Rules       []RuleConfig `yaml:"rules"`
	KeyStrategy string       `yaml:"key_strategy"`
	KeyHeader   string       `yaml:"key_header"`
}

type RuleConfig struct {
	Name     string        `yaml:"name"`
	Pattern  string        `yaml:"pattern"`
	Capacity int64         `yaml:"capacity"`
	Rate     float64       `yaml:"rate"`
	Window   time.Duration `yaml:"window"`
}

type CircuitBreakerConfig struct {
	MaxFailures         int           `yaml:"max_failures"`
	Timeout             time.Duration `yaml:"timeout"`
	HalfOpenMaxRequests int           `yaml:"half_open_max_requests"`
}

type MetricsConfig struct {
	Enabled   bool   `yaml:"enabled"`
	Path      string `yaml:"path"`
	Namespace string `yaml:"namespace"`
}

type LoggingConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
	Output string `yaml:"output"`
}

var envPattern = regexp.MustCompile(`\$\{([^:}]+)(?::([^}]*))?\}`)

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file: %w", err)
	}

	expanded := envPattern.ReplaceAllStringFunc(string(data), func(match string) string {
		groups := envPattern.FindStringSubmatch(match)
		if val, ok := os.LookupEnv(groups[1]); ok {
			return val
		}
		if len(groups) > 2 {
			return groups[2]
		}
		return match
	})

	cfg := &Config{}
	if err := yaml.Unmarshal([]byte(expanded), cfg); err != nil {
		return nil, fmt.Errorf("parsing config file: %w", err)
	}

	applyDefaults(cfg)

	if err := validate(cfg); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	return cfg, nil
}

func applyDefaults(cfg *Config) {
	if cfg.Server.Host == "" {
		cfg.Server.Host = "0.0.0.0"
	}
	if cfg.Server.Port == 0 {
		cfg.Server.Port = 8080
	}
	if cfg.Server.ReadTimeout == 0 {
		cfg.Server.ReadTimeout = 5 * time.Second
	}
	if cfg.Server.WriteTimeout == 0 {
		cfg.Server.WriteTimeout = 10 * time.Second
	}
	if cfg.Server.IdleTimeout == 0 {
		cfg.Server.IdleTimeout = 120 * time.Second
	}
	if cfg.Server.ShutdownTimeout == 0 {
		cfg.Server.ShutdownTimeout = 15 * time.Second
	}
	if cfg.Redis.PoolSize == 0 {
		cfg.Redis.PoolSize = 100
	}
	if cfg.Redis.MinIdleConns == 0 {
		cfg.Redis.MinIdleConns = 20
	}
	if cfg.Redis.DialTimeout == 0 {
		cfg.Redis.DialTimeout = 5 * time.Second
	}
	if cfg.Redis.ReadTimeout == 0 {
		cfg.Redis.ReadTimeout = 3 * time.Second
	}
	if cfg.Redis.WriteTimeout == 0 {
		cfg.Redis.WriteTimeout = 3 * time.Second
	}
	if cfg.Redis.MaxRetries == 0 {
		cfg.Redis.MaxRetries = 3
	}
	if cfg.RateLimiter.Algorithm == "" {
		cfg.RateLimiter.Algorithm = "token_bucket"
	}
	if cfg.RateLimiter.KeyStrategy == "" {
		cfg.RateLimiter.KeyStrategy = "ip"
	}
	if cfg.RateLimiter.DefaultRule.Capacity == 0 {
		cfg.RateLimiter.DefaultRule.Capacity = 100
	}
	if cfg.RateLimiter.DefaultRule.Rate == 0 {
		cfg.RateLimiter.DefaultRule.Rate = 10
	}
	if cfg.RateLimiter.DefaultRule.Window == 0 {
		cfg.RateLimiter.DefaultRule.Window = 60 * time.Second
	}
	if cfg.CircuitBreaker.MaxFailures == 0 {
		cfg.CircuitBreaker.MaxFailures = 5
	}
	if cfg.CircuitBreaker.Timeout == 0 {
		cfg.CircuitBreaker.Timeout = 30 * time.Second
	}
	if cfg.CircuitBreaker.HalfOpenMaxRequests == 0 {
		cfg.CircuitBreaker.HalfOpenMaxRequests = 3
	}
	if cfg.Metrics.Path == "" {
		cfg.Metrics.Path = "/metrics"
	}
	if cfg.Metrics.Namespace == "" {
		cfg.Metrics.Namespace = "rate_limiter"
	}
	if cfg.Logging.Level == "" {
		cfg.Logging.Level = "info"
	}
	if cfg.Logging.Format == "" {
		cfg.Logging.Format = "json"
	}
}

func validate(cfg *Config) error {
	if len(cfg.Redis.Addresses) == 0 {
		return fmt.Errorf("at least one redis address is required")
	}
	if cfg.RateLimiter.DefaultRule.Capacity <= 0 {
		return fmt.Errorf("default rule capacity must be positive")
	}
	if cfg.RateLimiter.DefaultRule.Rate <= 0 {
		return fmt.Errorf("default rule rate must be positive")
	}
	validAlgorithms := map[string]bool{"token_bucket": true, "sliding_window": true}
	if !validAlgorithms[cfg.RateLimiter.Algorithm] {
		return fmt.Errorf("unsupported algorithm: %s", cfg.RateLimiter.Algorithm)
	}
	validStrategies := map[string]bool{"ip": true, "api_key": true, "header": true, "composite": true}
	if !validStrategies[cfg.RateLimiter.KeyStrategy] {
		return fmt.Errorf("unsupported key strategy: %s", cfg.RateLimiter.KeyStrategy)
	}
	return nil
}
