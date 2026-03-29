# Distributed Rate Limiter

A production-grade distributed rate limiter written in Go, using the **Token Bucket** and **Sliding Window** algorithms backed by Redis. Designed to operate correctly across multiple server instances with sub-millisecond decision latency.

## Architecture

```
Client Request
      │
      ▼
┌─────────────┐     ┌──────────────────────────────────┐
│  HTTP Layer │────▶│  Middleware Chain                 │
│  (net/http) │     │  Recovery → Logging → RateLimit   │
└─────────────┘     └──────────────┬───────────────────┘
                                   │
                    ┌──────────────▼───────────────────┐
                    │  Key Extractor                    │
                    │  IP / API Key / Composite         │
                    └──────────────┬───────────────────┘
                                   │
                    ┌──────────────▼───────────────────┐
                    │  Rate Limiter Engine              │
                    │  Rule Resolver (path matching)    │
                    └──────────────┬───────────────────┘
                                   │
              ┌────────────────────┼─────────────────────┐
              │                                           │
 ┌────────────▼──────────┐           ┌───────────────────▼────┐
 │  Token Bucket         │           │  Sliding Window         │
 │  Atomic Lua Script    │           │  Atomic Lua Script      │
 └────────────┬──────────┘           └───────────────┬────────┘
              │                                       │
              └────────────────┬──────────────────────┘
                               │
               ┌───────────────▼──────────────────────┐
               │  Circuit Breaker                      │
               │  Closed → Open → Half-Open            │
               └───────────────┬──────────────────────┘
                               │
               ┌───────────────▼──────────────────────┐
               │  Redis Pool (Consistent Hashing)      │
               │  Node 1 │ Node 2 │ Node 3             │
               └──────────────────────────────────────┘
```

## Features

- **Token Bucket Algorithm** — smooth rate limiting with burst support; atomically enforced via Lua scripts in Redis
- **Sliding Window Algorithm** — strict per-window limits using Redis sorted sets
- **Consistent Hashing** — keys are distributed across Redis nodes deterministically; adding/removing nodes causes minimal key remapping
- **Circuit Breaker** — three-state FSM (Closed / Open / Half-Open) protects the system when Redis is unavailable; fails open to avoid cascading failures
- **Multiple Key Strategies** — rate limit by IP, API key, custom header, or a composite of method + path + IP
- **Per-Route Rules** — glob pattern matching maps endpoints to different rate limit configurations
- **Prometheus Metrics** — counters, histograms, and gauges exposed at `/metrics`
- **Grafana Dashboard** — pre-provisioned dashboard for request throughput, rejection rate, and evaluation latency
- **Structured Logging** — JSON logs via zerolog with configurable levels
- **Graceful Shutdown** — drains in-flight requests before stopping
- **Health & Readiness Endpoints** — `/health` (liveness) and `/ready` (readiness with Redis probe)

## Algorithms

### Token Bucket

Each client gets a "bucket" with a maximum capacity. Tokens refill at a constant rate. Each request consumes one token. If the bucket is empty, the request is rejected.

```
Capacity:  60 tokens
Rate:      10 tokens/second
Burst:     up to 60 requests instantly, then sustained at 10 req/s
```

The entire check-and-update is a single **atomic Lua script** in Redis — no race conditions across instances.

### Sliding Window

Tracks every request timestamp in a Redis sorted set. On each request, removes timestamps older than the window, counts the remainder, and allows or rejects accordingly.

```
Capacity:  20 requests
Window:    60 seconds
```

## API Endpoints

| Method | Path | Description | Default Limit |
|--------|------|-------------|---------------|
| GET | `/api/v1/resource` | Standard resource fetch | 60 req/min |
| GET | `/api/v1/search` | Search (expensive) | 20 req/min |
| POST | `/api/v1/submit` | Submit task | 60 req/min |
| GET | `/api/v2/resource` | Premium resource | 200 req/min |
| GET | `/health` | Liveness probe | No limit |
| GET | `/ready` | Readiness probe | No limit |
| GET | `/metrics` | Prometheus metrics | No limit |
| GET | `/info` | Service info | No limit |

### Rate Limit Response Headers

Every rate-limited response includes:

```
X-RateLimit-Limit:     60
X-RateLimit-Remaining: 43
X-RateLimit-Reset:     1711234567
```

When the limit is exceeded (HTTP 429):

```json
{
  "error": "rate limit exceeded",
  "retry_after_ms": 4200,
  "limit": 60,
  "remaining": 0
}
```

## Quick Start

### With Docker Compose (recommended)

```bash
git clone https://github.com/KhushAhuja/distributed-rate-limiter
cd distributed-rate-limiter
docker compose -f deployments/docker-compose.yml up --build
```

Services:
- Rate Limiter API: http://localhost:8080
- Prometheus:       http://localhost:9090
- Grafana:          http://localhost:3000  (admin / ratelimiter)

### Test it

```bash
# Allow request
curl -i http://localhost:8080/api/v1/resource

# Hit the limit (search endpoint: 20 req/min)
for i in $(seq 1 25); do
  curl -s -o /dev/null -w "%{http_code}\n" http://localhost:8080/api/v1/search
done

# Health check
curl http://localhost:8080/health | jq .

# Service info
curl http://localhost:8080/info | jq .
```

### Local Development

```bash
# Prerequisites: Go 1.22+, Redis running on localhost:6379
go mod download
go run ./cmd/server
```

## Configuration

All configuration lives in `config/config.yaml`. Environment variables override values using `${VAR:default}` syntax.

```yaml
rate_limiter:
  algorithm: "token_bucket"   # or "sliding_window"
  key_strategy: "composite"   # ip | api_key | header | composite
  rules:
    - name: "api_standard"
      pattern: "/api/v1/*"
      capacity: 60
      rate: 10               # tokens per second (token_bucket)
      window: 60s            # window size (sliding_window)
```

Key environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `REDIS_ADDR` | `localhost:6379` | Redis address |
| `REDIS_PASSWORD` | `` | Redis password |

## Project Structure

```
.
├── cmd/server/          # Application entry point
├── config/              # YAML configuration
├── deployments/         # Docker, Docker Compose, Prometheus, Grafana
├── internal/
│   ├── config/          # Config loading + validation
│   ├── healthcheck/     # Liveness + readiness probes
│   ├── keyextractor/    # Rate limit key strategies
│   ├── limiter/         # Token bucket, sliding window, engine
│   ├── metrics/         # Prometheus collector
│   ├── middleware/      # HTTP middleware chain
│   ├── server/          # HTTP server + handlers
│   └── storage/         # Redis pool + circuit breaker
└── pkg/
    └── consistent/      # Consistent hash ring
```

## Observability

Prometheus metrics exposed at `/metrics`:

| Metric | Type | Description |
|--------|------|-------------|
| `rate_limiter_requests_total` | Counter | Total evaluated requests |
| `rate_limiter_requests_allowed_total` | Counter | Allowed requests |
| `rate_limiter_requests_rejected_total` | Counter | Rejected requests |
| `rate_limiter_evaluation_duration_seconds` | Histogram | Decision latency |
| `rate_limiter_circuit_breaker_trips_total` | Counter | Circuit breaker trips |
| `rate_limiter_active_connections` | Gauge | Active HTTP connections |

## Tech Stack

- **Go 1.22** — core language
- **Redis 7** — distributed state store
- **go-redis/v9** — Redis client
- **zerolog** — structured logging
- **prometheus/client_golang** — metrics
- **Prometheus + Grafana** — observability stack
- **Docker + Docker Compose** — containerization
