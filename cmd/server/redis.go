package main

import (
	"time"

	"github.com/redis/go-redis/v9"
)

// Redis only holds a cache and carries change events, and every caller can
// continue without it. The client defaults (5s reads, 5s dials with 5 attempts,
// 3 retries) let one command against an unresponsive Redis block for longer
// than a typical request deadline, so the fallback to the database never runs.
const (
	defaultRedisReadTimeout = 500 * time.Millisecond
	defaultRedisDialTimeout = time.Second
	defaultRedisDialRetries = 1
	defaultRedisMaxRetries  = 1
)

// applyRedisDefaults bounds how long a Redis command can block. Values set in
// REDIS_URL (for example ?read_timeout=2s) take precedence.
func applyRedisDefaults(opts *redis.Options) {
	if opts.ReadTimeout == 0 {
		// The client also uses this as the write timeout when none is set.
		opts.ReadTimeout = defaultRedisReadTimeout
	}
	if opts.DialTimeout == 0 {
		opts.DialTimeout = defaultRedisDialTimeout
	}
	if opts.DialerRetries == 0 {
		opts.DialerRetries = defaultRedisDialRetries
	}
	if opts.MaxRetries == 0 {
		opts.MaxRetries = defaultRedisMaxRetries
	}
}
