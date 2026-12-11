package redisclient

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

var fixedWindowScript = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if tonumber(current) == 1 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return current
`)

type memRateBucket struct {
	count     int64
	expiresAt time.Time
}

type Client struct {
	rdb        *redis.Client
	mu         sync.Mutex
	memBuckets map[string]memRateBucket
}

func New(redisURL string) (*Client, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}
	opts.DialTimeout = 5 * time.Second
	opts.ReadTimeout = 3 * time.Second
	opts.WriteTimeout = 3 * time.Second
	return &Client{
		rdb:        redis.NewClient(opts),
		memBuckets: make(map[string]memRateBucket),
	}, nil
}

func (c *Client) Close() error {
	if c == nil || c.rdb == nil {
		return nil
	}
	return c.rdb.Close()
}

func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.rdb == nil {
		return fmt.Errorf("redis client is nil")
	}
	return c.rdb.Ping(ctx).Err()
}

func (c *Client) fallbackRateLimit(key string, limit int64, window time.Duration) (bool, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.memBuckets == nil {
		c.memBuckets = make(map[string]memRateBucket)
	}
	now := time.Now()
	if len(c.memBuckets) > 4096 {
		for k, v := range c.memBuckets {
			if now.After(v.expiresAt) {
				delete(c.memBuckets, k)
			}
		}
	}
	b, ok := c.memBuckets[key]
	if !ok || now.After(b.expiresAt) {
		b = memRateBucket{count: 1, expiresAt: now.Add(window)}
	} else {
		b.count++
	}
	c.memBuckets[key] = b
	rem := limit - b.count
	if rem < 0 {
		rem = 0
	}
	return b.count <= limit, rem
}

var defaultNilLimiter = &Client{memBuckets: make(map[string]memRateBucket)}

// AllowRateLimit applies a fixed-window atomic rate limit counter in Redis,
// falling back to an in-memory limiter if Redis is unavailable (never failing open).
func (c *Client) AllowRateLimit(ctx context.Context, key string, limit int64, window time.Duration) (bool, int64, error) {
	if c == nil || c.rdb == nil {
		allowed, rem := defaultNilLimiter.fallbackRateLimit(key, limit, window)
		return allowed, rem, nil
	}
	ms := window.Milliseconds()
	if ms < 1000 {
		ms = 1000
	}
	val, err := fixedWindowScript.Run(ctx, c.rdb, []string{key}, ms).Int64()
	if err != nil {
		allowed, rem := c.fallbackRateLimit(key, limit, window)
		return allowed, rem, err
	}
	remaining := limit - val
	if remaining < 0 {
		remaining = 0
	}
	return val <= limit, remaining, nil
}

func (c *Client) GetJSON(ctx context.Context, key string, dest any) (bool, error) {
	if c == nil || c.rdb == nil {
		return false, nil
	}
	raw, err := c.rdb.Get(ctx, key).Bytes()
	if err == redis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		return false, err
	}
	return true, nil
}

func (c *Client) SetJSON(ctx context.Context, key string, value any, ttl time.Duration) error {
	if c == nil || c.rdb == nil {
		return nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return c.rdb.Set(ctx, key, raw, ttl).Err()
}
