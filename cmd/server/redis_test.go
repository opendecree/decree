package main

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyRedisDefaults(t *testing.T) {
	opts, err := redis.ParseURL("redis://localhost:6379")
	require.NoError(t, err)

	applyRedisDefaults(opts)

	assert.Equal(t, defaultRedisReadTimeout, opts.ReadTimeout)
	assert.Equal(t, defaultRedisDialTimeout, opts.DialTimeout)
	assert.Equal(t, defaultRedisDialRetries, opts.DialerRetries)
	assert.Equal(t, defaultRedisMaxRetries, opts.MaxRetries)
}

func TestApplyRedisDefaults_URLTakesPrecedence(t *testing.T) {
	opts, err := redis.ParseURL("redis://localhost:6379?read_timeout=2s&dial_timeout=3s&dialer_retries=4&max_retries=5")
	require.NoError(t, err)

	applyRedisDefaults(opts)

	assert.Equal(t, 2*time.Second, opts.ReadTimeout)
	assert.Equal(t, 3*time.Second, opts.DialTimeout)
	assert.Equal(t, 4, opts.DialerRetries)
	assert.Equal(t, 5, opts.MaxRetries)
}

// A frozen Redis still accepts connections (the kernel does that) but never
// answers, which is slower to detect than a refused connection.
func TestApplyRedisDefaults_BoundsUnresponsiveServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	opts, err := redis.ParseURL("redis://" + ln.Addr().String())
	require.NoError(t, err)
	applyRedisDefaults(opts)
	client := redis.NewClient(opts)
	t.Cleanup(func() { _ = client.Close() })

	start := time.Now()
	err = client.Get(context.Background(), "k").Err()

	require.Error(t, err)
	assert.Less(t, time.Since(start), 4*time.Second)
}
