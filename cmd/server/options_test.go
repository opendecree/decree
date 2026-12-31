package main

import (
	"io"
	"io/fs"
	"log/slog"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"golang.org/x/time/rate"
	"google.golang.org/grpc"

	"github.com/opendecree/decree/internal/ratelimit"
	"github.com/opendecree/decree/internal/server"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func baseServerCfg() serverConfig {
	return serverConfig{
		EnableServices:      []string{"schema", "config", "audit"},
		GRPCMaxRecvMsgBytes: 4 << 20,
		GRPCMaxSendMsgBytes: 4 << 20,
	}
}

func newTestRateLimiter() *ratelimit.Interceptor {
	lim := ratelimit.NewInProcess(rate.Limit(1), 1)
	return ratelimit.New(ratelimit.Config{Authenticated: lim})
}

func TestBuildServerOptions_TLS(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = false
	tlsCfg := &server.TLSConfig{CertFile: "cert.pem", KeyFile: "key.pem"}

	got := buildServerOptions(cfg, discardLogger(), nil, tlsCfg, nil, nil)

	assert.True(t, got.UseTLS, "expected TLS branch")
	assert.False(t, got.UseInsecure, "expected insecure branch off")
	assert.False(t, got.HasRateLimiter, "rate limiter should not be wired when nil")
	assert.Len(t, got.Opts, 6, "5 base options + TLS option")
}

func TestBuildServerOptions_Insecure(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true

	got := buildServerOptions(cfg, discardLogger(), nil, nil, nil, nil)

	assert.False(t, got.UseTLS)
	assert.True(t, got.UseInsecure)
	assert.Len(t, got.Opts, 6, "5 base options + Insecure option")
}

func TestBuildServerOptions_RateLimiterWired(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true

	got := buildServerOptions(cfg, discardLogger(), nil, nil, newTestRateLimiter(), nil)

	assert.True(t, got.HasRateLimiter, "non-nil rate limiter must be wired into the option slice")
	assert.Len(t, got.Opts, 7, "5 base options + Insecure + RateLimiter")
}

func TestBuildServerOptions_RateLimiterAbsent(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true

	got := buildServerOptions(cfg, discardLogger(), nil, nil, nil, nil)

	assert.False(t, got.HasRateLimiter, "nil rate limiter must not produce a WithRateLimiter option")
	assert.Len(t, got.Opts, 6)
}

func TestBuildServerOptions_PreAuthLimiterWired(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true

	got := buildServerOptions(cfg, discardLogger(), nil, nil, nil, newTestRateLimiter())

	assert.True(t, got.HasPreAuthLimiter, "non-nil pre-auth limiter must be wired into the option slice")
	assert.Len(t, got.Opts, 7, "5 base options + Insecure + PreAuthLimiter")
}

func TestBuildServerOptions_ReflectionWired(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true
	cfg.EnableReflection = true

	got := buildServerOptions(cfg, discardLogger(), nil, nil, nil, nil)

	assert.True(t, got.HasReflection, "EnableReflection=true must wire WithReflection option")
	assert.Len(t, got.Opts, 7, "5 base options + Insecure + Reflection")
}

func TestBuildServerOptions_ReflectionAbsent(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true
	cfg.EnableReflection = false

	got := buildServerOptions(cfg, discardLogger(), nil, nil, nil, nil)

	assert.False(t, got.HasReflection, "EnableReflection=false must not wire WithReflection option")
	assert.Len(t, got.Opts, 6)
}

func TestBuildServerOptions_ExtraGRPCOpts(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true
	extra := []grpc.ServerOption{grpc.MaxConcurrentStreams(42)}

	got := buildServerOptions(cfg, discardLogger(), extra, nil, nil, nil)

	assert.Len(t, got.Opts, 6, "extra grpc opts go inside WithGRPCServerOptions, not as separate options")
}

func TestBuildServerOptions_DefaultTimeoutWired(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true
	cfg.GRPCDefaultTimeout = 30 * time.Second

	got := buildServerOptions(cfg, discardLogger(), nil, nil, nil, nil)

	assert.True(t, got.HasDefaultTimeout, "non-zero GRPCDefaultTimeout must be wired")
	assert.Len(t, got.Opts, 7, "5 base options + Insecure + DefaultTimeout")
}

func TestBuildServerOptions_DefaultTimeoutAbsent(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true

	got := buildServerOptions(cfg, discardLogger(), nil, nil, nil, nil)

	assert.False(t, got.HasDefaultTimeout, "zero GRPCDefaultTimeout must not produce an option")
	assert.Len(t, got.Opts, 6)
}

func TestBuildGatewayOptions_TLS(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = false
	gwTLS := &server.GatewayTLSConfig{CAFile: "ca.pem"}

	got := buildGatewayOptions(cfg, discardLogger(), []byte(`{}`), gwTLS, &server.TLSConfig{}, nil)

	assert.True(t, got.UseTLS)
	assert.False(t, got.UseInsecure)
	assert.True(t, got.HasServerTLS, "the HTTP listener must use TLS by default")
	assert.False(t, got.HasPlaintextTerminator)
	assert.False(t, got.HasUI)
	assert.Len(t, got.Opts, 6, "4 base options + TLS + ServerTLS")
}

func TestBuildGatewayOptions_TLSAllowPlaintextHTTP(t *testing.T) {
	cfg := baseServerCfg()
	cfg.HTTPAllowPlaintext = true

	got := buildGatewayOptions(cfg, discardLogger(), []byte(`{}`), &server.GatewayTLSConfig{}, &server.TLSConfig{}, nil)

	assert.True(t, got.UseTLS, "the gRPC dial must still use TLS")
	assert.False(t, got.HasServerTLS)
	assert.True(t, got.HasPlaintextTerminator)
	assert.Len(t, got.Opts, 6, "4 base options + TLS + PlaintextTerminator")
}

func TestBuildGatewayOptions_Insecure(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true

	got := buildGatewayOptions(cfg, discardLogger(), []byte(`{}`), nil, nil, nil)

	assert.False(t, got.UseTLS)
	assert.True(t, got.UseInsecure)
	assert.True(t, got.HasPlaintextTerminator, "InsecureListen must wire PlaintextTerminator")
	assert.False(t, got.HasUI)
	assert.Len(t, got.Opts, 6, "4 base options + Insecure + PlaintextTerminator")
}

func TestBuildGatewayOptions_UIWired(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true
	testFS := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<html/>")}}

	got := buildGatewayOptions(cfg, discardLogger(), []byte(`{}`), nil, nil, fs.FS(testFS))

	assert.True(t, got.HasUI, "non-nil uiFS must be wired into the option slice")
	assert.Len(t, got.Opts, 7, "4 base options + Insecure + PlaintextTerminator + UI")
}

func TestBuildGatewayOptions_UIAbsent(t *testing.T) {
	cfg := baseServerCfg()
	cfg.InsecureListen = true

	got := buildGatewayOptions(cfg, discardLogger(), []byte(`{}`), nil, nil, nil)

	assert.False(t, got.HasUI, "nil uiFS must not produce a WithUI option")
	assert.Len(t, got.Opts, 6)
}
