package limiter

import "github.com/redis/go-redis/v9"

var tokenBucketScript = redis.NewScript(`
local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local refill_rate = tonumber(ARGV[2])
local now = tonumber(ARGV[3])
local requested = tonumber(ARGV[4])

local bucket = redis.call('hmget', key, 'tokens', 'last_refill')
local tokens = tonumber(bucket[1])
local last_refill = tonumber(bucket[2])

if tokens == nil then
    tokens = capacity
    last_refill = now
end

local delta = math.max(0, now - last_refill)
local refill = delta * refill_rate / 1000
tokens = math.min(capacity, tokens + refill)

local allowed = 0
local remaining = math.floor(tokens)
local retry_after = 0

if tokens >= requested then
    tokens = tokens - requested
    allowed = 1
    remaining = math.floor(tokens)
else
    retry_after = math.ceil((requested - tokens) / refill_rate * 1000)
end

redis.call('hmset', key, 'tokens', tostring(tokens), 'last_refill', tostring(now))
local ttl = math.ceil(capacity / refill_rate * 1000) + 1000
redis.call('pexpire', key, ttl)

return {allowed, remaining, capacity, retry_after}
`)

var slidingWindowScript = redis.NewScript(`
local key = KEYS[1]
local window_ms = tonumber(ARGV[1])
local limit = tonumber(ARGV[2])
local now = tonumber(ARGV[3])
local member_id = ARGV[4]

redis.call('zremrangebyscore', key, '-inf', tostring(now - window_ms))
local current = redis.call('zcard', key)

if current < limit then
    redis.call('zadd', key, tostring(now), member_id)
    redis.call('pexpire', key, window_ms)
    return {1, limit - current - 1, limit, 0}
end

local oldest = redis.call('zrange', key, 0, 0, 'WITHSCORES')
local retry_after = 0
if #oldest >= 2 then
    retry_after = window_ms - (now - tonumber(oldest[2]))
end

return {0, 0, limit, retry_after}
`)
