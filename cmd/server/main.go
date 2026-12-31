package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"

	pb "github.com/opendecree/decree/api/centralconfig/v1"
	"github.com/opendecree/decree/internal/audit"
	"github.com/opendecree/decree/internal/auth"
	"github.com/opendecree/decree/internal/cache"
	"github.com/opendecree/decree/internal/config"
	"github.com/opendecree/decree/internal/pubsub"
	"github.com/opendecree/decree/internal/ratelimit"
	"github.com/opendecree/decree/internal/schema"
	"github.com/opendecree/decree/internal/server"
	"github.com/opendecree/decree/internal/storage"
	"github.com/opendecree/decree/internal/storage/domain"
	"github.com/opendecree/decree/internal/telemetry"
	ui "github.com/opendecree/decree/internal/ui"
	"github.com/opendecree/decree/internal/validation"
	"github.com/opendecree/decree/internal/version"

	"golang.org/x/time/rate"
)

//go:embed openapi.json
var openAPISpec []byte

func main() {
	os.Exit(run())
}

func run() int {
	cfg := loadConfig()
	otelCfg := telemetry.ConfigFromEnv()

	logger := newLogger(cfg.LogLevel)
	logger.Info("starting decree", "version", version.Version, "commit", version.Commit)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Telemetry.
	otelShutdown, err := telemetry.Init(ctx, otelCfg)
	if err != nil {
		logger.ErrorContext(ctx, "failed to initialize telemetry", "error", err)
		return 1
	}
	defer func() { _ = otelShutdown(ctx) }()
	if otelCfg.Enabled {
		logger.InfoContext(ctx, "telemetry enabled",
			"traces_grpc", otelCfg.TracesGRPC,
			"traces_db", otelCfg.TracesDB,
			"traces_redis", otelCfg.TracesRedis,
			"metrics_grpc", otelCfg.MetricsGRPC,
			"metrics_db_pool", otelCfg.MetricsDBPool,
			"metrics_cache", otelCfg.MetricsCache,
			"metrics_config", otelCfg.MetricsConfig,
			"metrics_schema", otelCfg.MetricsSchema,
		)
	}

	// Storage backend.
	pubSubMetrics := telemetry.NewPubSubMetrics(otelCfg)

	var (
		configStore      config.Store
		schemaStoreVal   schema.Store
		auditStoreVal    audit.Store
		configCache      cache.ConfigCache
		idempotencyCache cache.IdempotencyCache
		publisher        pubsub.Publisher
		subscriber       pubsub.Subscriber
		validatorStore   validation.Store
	)

	if cfg.StorageBackend == "memory" {
		logger.InfoContext(ctx, "using in-memory storage (no PostgreSQL or Redis required)")
		memConfig := config.NewMemoryStore()
		memSchema := schema.NewMemoryStore()
		configStore = memConfig
		schemaStoreVal = memSchema
		auditStoreVal = audit.NewMemoryStore()
		configCache = cache.NewMemoryCache(ctx, 0)
		idempotencyCache = cache.NewMemoryIdempotencyCache(ctx, 0)
		memOpts := []pubsub.MemoryOption{pubsub.WithLogger(logger)}
		if counter, ok := pubSubMetrics.DroppedCounter(); ok {
			memOpts = append(memOpts, pubsub.WithDroppedCounter(counter))
		}
		memPubSub := pubsub.NewMemoryPubSub(memOpts...)
		publisher = memPubSub
		subscriber = memPubSub
		defer func() { _ = publisher.Close() }()
		// Validator needs tenant/schema data — use schema store via adapter.
		validatorStore = &validation.SchemaStoreAdapter{
			GetTenantByIDFn: memSchema.GetTenantByID,
			GetSchemaVersionFn: func(ctx context.Context, schemaID string, version int32) (domain.SchemaVersion, error) {
				return memSchema.GetSchemaVersion(ctx, schema.GetSchemaVersionParams{SchemaID: schemaID, Version: version})
			},
			GetSchemaFieldsFn: memSchema.GetSchemaFields,
		}
	} else {
		// Parse Redis URL up-front so a malformed URL fails before we spawn
		// any connect goroutines (also avoids a torn-down DB pool on URL error).
		redisOpts, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			logger.ErrorContext(ctx, "failed to parse redis url", "error", err)
			return 1
		}
		applyRedisDefaults(redisOpts)

		// Connect to PostgreSQL and Redis in parallel — independent backends,
		// each blocking on network I/O. First failure cancels the other.
		var (
			db          *storage.DB
			redisClient *redis.Client
		)
		initG, initCtx := errgroup.WithContext(ctx)
		initG.Go(func() error {
			var dbOpts []storage.Option
			dbOpts = append(dbOpts, storage.WithPoolConfig(poolConfigFromServerCfg(cfg)))
			if otelCfg.TracesDB {
				dbOpts = append(dbOpts, storage.WithTracer(otelpgx.NewTracer()))
			}
			d, err := storage.NewDB(initCtx, cfg.DBWriteURL, cfg.DBReadURL, dbOpts...)
			if err != nil {
				return fmt.Errorf("connect to database: %w", err)
			}
			db = d
			return nil
		})
		initG.Go(func() error {
			c := redis.NewClient(redisOpts)
			if err := c.Ping(initCtx).Err(); err != nil {
				_ = c.Close()
				return fmt.Errorf("connect to redis: %w", err)
			}
			if otelCfg.TracesRedis {
				if err := redisotel.InstrumentTracing(c); err != nil {
					_ = c.Close()
					return fmt.Errorf("instrument redis tracing: %w", err)
				}
			}
			redisClient = c
			return nil
		})
		if err := initG.Wait(); err != nil {
			// Either backend failed; close the survivor (if any) and bail.
			if db != nil {
				db.Close()
			}
			if redisClient != nil {
				_ = redisClient.Close()
			}
			logger.ErrorContext(ctx, "failed to initialize backends", "error", err)
			return 1
		}
		defer db.Close()
		defer func() { _ = redisClient.Close() }()
		logger.InfoContext(ctx, "connected to database")
		logger.InfoContext(ctx, "connected to redis")

		configStore = config.NewPGStore(db.WritePool, db.ReadPool)
		schemaStoreVal = schema.NewPGStore(db.WritePool, db.ReadPool)
		auditStoreVal = audit.NewPGStore(db.WritePool, db.ReadPool)
		configCache = cache.NewRedisCache(redisClient)
		idempotencyCache = cache.NewRedisIdempotencyCache(redisClient)
		publisher = pubsub.NewRedisPublisher(redisClient)
		subscriber = pubsub.NewRedisSubscriber(redisClient, logger)
		defer func() { _ = publisher.Close() }()
		defer func() { _ = subscriber.Close() }()
		validatorStore = configStore

		telemetry.StartDBPoolMetrics(ctx, otelCfg, db.WritePool, db.ReadPool)
	}

	// Auth interceptor.
	authMetrics := telemetry.NewAuthMetrics(otelCfg)
	var authInterceptor server.GRPCInterceptor
	if cfg.JWTJWKSURL != "" {
		jwtOpts := []auth.InterceptorOption{
			auth.WithIssuer(cfg.JWTIssuer),
			auth.WithLogger(logger),
		}
		if cfg.JWTAudience != "" {
			jwtOpts = append(jwtOpts, auth.WithAudience(cfg.JWTAudience))
		}
		if cfg.JWTLeeway > 0 {
			jwtOpts = append(jwtOpts, auth.WithLeeway(cfg.JWTLeeway))
		}
		if counter, ok := authMetrics.JWKSRefreshFailureCounter(); ok {
			jwtOpts = append(jwtOpts, auth.WithJWKSRefreshFailureCounter(counter))
		}
		jwtInterceptor, jwtErr := auth.NewInterceptor(ctx, cfg.JWTJWKSURL, jwtOpts...)
		if jwtErr != nil {
			logger.ErrorContext(ctx, "failed to create auth interceptor", "error", jwtErr)
			return 1
		}
		defer jwtInterceptor.Close()
		authInterceptor = jwtInterceptor
		logger.InfoContext(ctx, "JWT auth enabled", "jwks_url", cfg.JWTJWKSURL)
	} else {
		authInterceptor = auth.NewMetadataInterceptor(tenantResolver(schemaStoreVal), auth.WithMetadataLogger(logger))
		logger.InfoContext(ctx, "metadata auth enabled — pass x-subject, x-role, x-tenant-id headers")
	}

	// gRPC server with optional OTel stats handler.
	var extraOpts []grpc.ServerOption
	if otelCfg.TracesGRPC {
		extraOpts = append(extraOpts, grpc.StatsHandler(otelgrpc.NewServerHandler()))
	}

	var serverTLS *server.TLSConfig
	if !cfg.InsecureListen {
		serverTLS = &server.TLSConfig{
			CertFile:     cfg.TLSCertFile,
			KeyFile:      cfg.TLSKeyFile,
			ClientCAFile: cfg.TLSClientCAFile,
		}
	} else {
		logger.WarnContext(ctx, "INSECURE_LISTEN=1 set — gRPC server will accept plaintext connections (local dev only)")
	}

	// Rate limiter (nil when disabled; nil WithRateLimiter is a no-op).
	rlMetrics := telemetry.NewRateLimitMetrics(otelCfg)
	var rlInterceptor *ratelimit.Interceptor
	var preAuthInterceptor *ratelimit.Interceptor
	if cfg.RateLimitEnabled {
		rlCfg := ratelimit.Config{
			Anonymous:     ratelimit.NewInProcess(rate.Limit(cfg.RateLimitAnonRPS), cfg.RateLimitBurst),
			Authenticated: ratelimit.NewInProcess(rate.Limit(cfg.RateLimitAuthedRPS), cfg.RateLimitBurst),
			TrustedProxy:  cfg.RateLimitTrustedProxy,
		}
		if cfg.RateLimitSuperAdminRPS > 0 {
			rlCfg.SuperAdmin = ratelimit.NewInProcess(rate.Limit(cfg.RateLimitSuperAdminRPS), cfg.RateLimitBurst)
		}
		if cfg.RateLimitGlobalRPS > 0 {
			rlCfg.Global = ratelimit.NewInProcess(rate.Limit(cfg.RateLimitGlobalRPS), cfg.RateLimitBurst)
		}
		rlOpts := []ratelimit.Option{ratelimit.WithInterceptorLogger(logger)}
		if counter, ok := rlMetrics.Counter(); ok {
			rlOpts = append(rlOpts, ratelimit.WithRejectedCounter(counter))
		}
		rlInterceptor = ratelimit.New(rlCfg, rlOpts...)
		logger.InfoContext(ctx, "rate limiting enabled",
			"anon_rps", cfg.RateLimitAnonRPS,
			"authed_rps", cfg.RateLimitAuthedRPS,
			"superadmin_rps", cfg.RateLimitSuperAdminRPS,
			"global_rps", cfg.RateLimitGlobalRPS,
			"burst", cfg.RateLimitBurst,
		)

		if cfg.RateLimitPreAuthRPS > 0 {
			preAuthCfg := ratelimit.Config{
				Anonymous:    ratelimit.NewInProcess(rate.Limit(cfg.RateLimitPreAuthRPS), cfg.RateLimitBurst),
				TrustedProxy: cfg.RateLimitTrustedProxy,
			}
			preAuthInterceptor = ratelimit.New(preAuthCfg, ratelimit.WithInterceptorLogger(logger))
			logger.InfoContext(ctx, "pre-auth rate limiting enabled",
				"rps", cfg.RateLimitPreAuthRPS,
				"burst", cfg.RateLimitBurst,
			)
		}
	}

	if cfg.EnableReflection {
		logger.WarnContext(ctx, "ENABLE_REFLECTION=1 set — gRPC server reflection enabled (not recommended for production)")
	}

	// Convert concrete rate-limiter pointers to the GRPCInterceptor interface
	// using explicit nil guards — a nil *ratelimit.Interceptor assigned directly
	// to an interface would produce a non-nil interface wrapping a nil pointer.
	var rl, preAuth server.GRPCInterceptor
	if rlInterceptor != nil {
		rl = rlInterceptor
	}
	if preAuthInterceptor != nil {
		preAuth = preAuthInterceptor
	}
	srvBuild := buildServerOptions(cfg, logger, extraOpts, serverTLS, rl, preAuth)
	srv, err := server.New(cfg.GRPCPort, authInterceptor, srvBuild.Opts...)
	if err != nil {
		logger.ErrorContext(ctx, "failed to create server", "error", err)
		return 1
	}

	// Metrics (nil when disabled — all metric types handle nil receiver).
	cacheMetrics := telemetry.NewCacheMetrics(otelCfg)
	configMetrics := telemetry.NewConfigMetrics(otelCfg)
	schemaMetrics := telemetry.NewSchemaMetrics(otelCfg)
	validationMetrics := telemetry.NewValidationMetrics(otelCfg)

	// Validator factory (shared between schema + config services).
	// Start from DefaultLimits so fields not wired to env vars (e.g.
	// RegexMaxLength) keep their safe defaults rather than being zeroed.
	validationLimits := validation.DefaultLimits()
	validationLimits.CompileTimeout = cfg.SchemaCompileTimeout
	validationLimits.MaxDepth = cfg.SchemaMaxRefDepth
	validationLimits.MaxConcurrentCompiles = cfg.SchemaMaxConcurrentCompiles
	validatorOpts := []validation.Option{
		validation.WithLimits(validationLimits),
	}
	if counter, ok := validationMetrics.TimeoutCounter(); ok {
		validatorOpts = append(validatorOpts, validation.WithTimeoutCounter(counter))
	}
	if counter, ok := validationMetrics.RegexErrorCounter(); ok {
		validatorOpts = append(validatorOpts, validation.WithRegexErrorCounter(counter))
	}
	if gauge, ok := validationMetrics.InFlightGauge(); ok {
		validatorOpts = append(validatorOpts, validation.WithInFlightGauge(gauge))
	}
	if counter, ok := validationMetrics.CelCapExceededCounter(); ok {
		validatorOpts = append(validatorOpts, validation.WithCelCapCounter(counter))
	}
	if counter, ok := validationMetrics.CelSoftErrCounter(); ok {
		validatorOpts = append(validatorOpts, validation.WithCelSoftErrCounter(counter))
	}
	validatorFactory := validation.NewValidatorFactory(validatorStore, validatorOpts...)

	// Usage recorder — async batched read tracking for audit stats.
	var recorder *audit.UsageRecorder
	if cfg.UsageTrackingEnabled {
		recorder = audit.NewUsageRecorder(auditStoreVal,
			audit.WithFlushInterval(cfg.UsageFlushInterval),
			audit.WithLogger(logger),
		)
		go recorder.Start(ctx)
		logger.InfoContext(ctx, "usage tracking enabled", "flush_interval", cfg.UsageFlushInterval)
	} else {
		logger.InfoContext(ctx, "usage tracking disabled")
	}

	// Server info service — always registered, no auth.
	serverInfoSvc := server.NewServerService(server.Features{
		Schema:        srv.IsServiceEnabled("schema"),
		Config:        srv.IsServiceEnabled("config"),
		Audit:         srv.IsServiceEnabled("audit"),
		UsageTracking: cfg.UsageTrackingEnabled,
		JWTAuth:       cfg.JWTJWKSURL != "",
		HTTPGateway:   cfg.HTTPPort != "",
	})
	pb.RegisterServerServiceServer(srv.GRPCServer(), serverInfoSvc)

	// Register services.
	if srv.IsServiceEnabled("schema") {
		// Start from DefaultLimits so fields not wired to env vars (e.g.
		// RegexPatternMaxLength) keep their safe defaults rather than being zeroed.
		schemaLimits := schema.DefaultLimits()
		schemaLimits.MaxFields = cfg.SchemaMaxFields
		schemaLimits.MaxDocBytes = cfg.SchemaMaxDocBytes
		schemaLimits.MaxRemoveFields = cfg.SchemaMaxRemoveFields
		schemaSvc := schema.NewService(schemaStoreVal,
			schema.WithLogger(logger),
			schema.WithMetrics(schemaMetrics),
			schema.WithValidators(validatorFactory),
			schema.WithLimits(schemaLimits),
		)
		pb.RegisterSchemaServiceServer(srv.GRPCServer(), schemaSvc)
		srv.SetServiceHealthy("centralconfig.v1.SchemaService")
		logger.InfoContext(ctx, "schema service enabled")
	}
	if srv.IsServiceEnabled("config") {
		configSvc := config.NewService(configStore, configCache, publisher, subscriber,
			config.WithLogger(logger),
			config.WithCacheMetrics(cacheMetrics),
			config.WithMetrics(configMetrics),
			config.WithValidators(validatorFactory),
			config.WithRecorder(recorder),
			config.WithIdempotencyCache(idempotencyCache),
			config.WithLimits(config.Limits{
				MaxListLen:         cfg.ConfigMaxListLen,
				MaxDocBytes:        cfg.ConfigMaxDocBytes,
				MaxFieldValueBytes: cfg.ConfigMaxFieldValueBytes,
			}),
		)
		pb.RegisterConfigServiceServer(srv.GRPCServer(), configSvc)
		srv.SetServiceHealthy("centralconfig.v1.ConfigService")
		logger.InfoContext(ctx, "config service enabled")
	}
	if srv.IsServiceEnabled("audit") {
		auditSvc := audit.NewService(auditStoreVal, logger, func(ctx context.Context, idOrName string) (string, error) {
			resolved, err := tenantResolver(schemaStoreVal)(ctx, []string{idOrName})
			if err != nil {
				return "", err
			}
			r, ok := resolved[idOrName]
			if !ok {
				return "", fmt.Errorf("tenant not found: %s", idOrName)
			}
			return r, nil
		})
		pb.RegisterAuditServiceServer(srv.GRPCServer(), auditSvc)
		srv.SetServiceHealthy("centralconfig.v1.AuditService")
		logger.InfoContext(ctx, "audit service enabled")
	}

	// Optional HTTP gateway (REST/JSON proxy to gRPC).
	var gw *server.Gateway
	if cfg.HTTPPort != "" {
		var gwTLS *server.GatewayTLSConfig
		if !cfg.InsecureListen {
			gwTLS = &server.GatewayTLSConfig{
				CAFile:         cfg.TLSGatewayCAFile,
				ServerName:     cfg.TLSGatewayServerName,
				ClientCertFile: cfg.TLSGatewayClientCertFile,
				ClientKeyFile:  cfg.TLSGatewayClientKeyFile,
			}
		}

		var uiFS fs.FS
		if cfg.EnableUI {
			sub, subErr := fs.Sub(ui.FS, "dist")
			if subErr != nil {
				logger.ErrorContext(ctx, "failed to prepare UI filesystem", "error", subErr)
				return 1
			}
			uiFS = sub
		}
		if cfg.GatewayTrustedProxy {
			logger.WarnContext(ctx, "DECREE_GATEWAY_TRUSTED_PROXY=1 set — gateway will forward client-supplied auth headers; ensure a trusted proxy enforces authentication upstream")
		}
		if cfg.HTTPAllowPlaintext && !cfg.InsecureListen {
			logger.WarnContext(ctx, "HTTP_ALLOW_PLAINTEXT=1 set — HTTP gateway serves plaintext; ensure a proxy in front of it handles TLS")
		}
		gwBuild := buildGatewayOptions(cfg, logger, openAPISpec, gwTLS, serverTLS, uiFS)
		gw, err = server.NewGateway(ctx, cfg.HTTPPort, fmt.Sprintf("localhost:%s", cfg.GRPCPort), gwBuild.Opts...)
		if err != nil {
			logger.ErrorContext(ctx, "failed to create HTTP gateway", "error", err)
			return 1
		}
	}

	// Run gRPC + (optional) HTTP gateway under errgroup. First failure cancels
	// the group context; both serve loops are joined deterministically via
	// g.Wait below — no manual errCh / send-on-closed races.
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return srv.Serve(gctx) })
	if gw != nil {
		g.Go(func() error { return gw.Serve(gctx) })
	}

	// Wait for either a shutdown signal or an early serve failure.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case sig := <-sigCh:
		logger.InfoContext(ctx, "received signal, shutting down", "signal", sig)
	case <-gctx.Done():
		// A serve goroutine returned. The actual error is collected from g.Wait below.
	}

	// Trigger graceful shutdown. srv.Serve / gw.Serve do not unblock on ctx
	// cancellation — they need explicit Stop / Shutdown.
	cancel()
	recorder.Stop() // nil-safe; waits for final flush

	// Use a fresh context for the grace period — the original ctx is already
	// cancelled, so passing it would cause immediate timeout.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if gw != nil {
		gw.Shutdown(shutdownCtx)
	}
	srv.GracefulStop(shutdownCtx)

	if err := g.Wait(); err != nil && !errors.Is(err, context.Canceled) {
		logger.ErrorContext(ctx, "server error", "error", err)
		return 1
	}
	logger.InfoContext(ctx, "decree stopped")
	return 0
}

type serverConfig struct {
	GRPCPort                    string
	HTTPPort                    string
	StorageBackend              string
	DBWriteURL                  string
	DBReadURL                   string
	DBMaxConns                  int
	DBMinConns                  int
	DBMaxConnLifetime           time.Duration
	DBMaxConnIdleTime           time.Duration
	DBHealthCheckPeriod         time.Duration
	RedisURL                    string
	EnableServices              []string
	JWTIssuer                   string
	JWTAudience                 string
	JWTLeeway                   time.Duration
	JWTJWKSURL                  string
	LogLevel                    string
	UsageTrackingEnabled        bool
	UsageFlushInterval          time.Duration
	GRPCMaxRecvMsgBytes         int
	GRPCMaxSendMsgBytes         int
	SchemaMaxFields             int
	SchemaMaxDocBytes           int
	SchemaMaxRemoveFields       int
	SchemaCompileTimeout        time.Duration
	SchemaMaxRefDepth           int
	SchemaMaxConcurrentCompiles int
	ConfigMaxListLen            int
	ConfigMaxDocBytes           int
	ConfigMaxFieldValueBytes    int
	InsecureListen              bool
	HTTPAllowPlaintext          bool
	TLSCertFile                 string
	TLSKeyFile                  string
	TLSClientCAFile             string
	TLSGatewayCAFile            string
	TLSGatewayServerName        string
	TLSGatewayClientCertFile    string
	TLSGatewayClientKeyFile     string
	RateLimitEnabled            bool
	RateLimitAnonRPS            float64
	RateLimitAuthedRPS          float64
	RateLimitSuperAdminRPS      float64 // 0 = unlimited
	RateLimitGlobalRPS          float64 // 0 = no global cap
	RateLimitPreAuthRPS         float64 // 0 = disabled
	RateLimitTrustedProxy       bool    // trust x-forwarded-for for anon IP keying
	RateLimitBurst              int
	EnableReflection            bool
	EnableUI                    bool
	GatewayTrustedProxy         bool
	GRPCDefaultTimeout          time.Duration // 0 = disabled
}

// tenantResolver creates an auth.TenantResolver from a schema store.
// UUIDs pass through; name slugs are resolved in a single batch query.
func tenantResolver(store schema.Store) auth.TenantResolver {
	return func(ctx context.Context, ids []string) (map[string]string, error) {
		result := make(map[string]string, len(ids))
		var slugs []string
		for _, id := range ids {
			if domain.IsUUID(id) {
				result[id] = id
			} else {
				slugs = append(slugs, id)
			}
		}
		if len(slugs) == 0 {
			return result, nil
		}
		tenants, err := store.GetTenantsByNames(ctx, slugs)
		if err != nil {
			return nil, err
		}
		for _, t := range tenants {
			result[t.Name] = t.ID
		}
		return result, nil
	}
}

func poolConfigFromServerCfg(cfg serverConfig) storage.PoolConfig {
	return storage.PoolConfig{
		MaxConns:          int32(cfg.DBMaxConns),
		MinConns:          int32(cfg.DBMinConns),
		MaxConnLifetime:   cfg.DBMaxConnLifetime,
		MaxConnIdleTime:   cfg.DBMaxConnIdleTime,
		HealthCheckPeriod: cfg.DBHealthCheckPeriod,
	}
}

func loadConfig() serverConfig {
	enableServices := getEnv("ENABLE_SERVICES", "schema,config,audit")
	dbWriteURL := getEnv("DB_WRITE_URL", "")
	dbReadURL := getEnv("DB_READ_URL", dbWriteURL)
	dbMaxConnLifetime := parseEnvDuration("DB_MAX_CONN_LIFETIME", 0)
	dbMaxConnIdleTime := parseEnvDuration("DB_MAX_CONN_IDLE_TIME", 0)
	dbHealthCheckPeriod := parseEnvDuration("DB_HEALTH_CHECK_PERIOD", 0)

	flushInterval := 30 * time.Second
	if v := getEnv("USAGE_FLUSH_INTERVAL", ""); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			flushInterval = d
		}
	}

	compileTimeout := 5 * time.Second
	if v := getEnv("SCHEMA_COMPILE_TIMEOUT", ""); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			slog.Error("invalid duration env var", "key", "SCHEMA_COMPILE_TIMEOUT", "value", v, "error", err)
			os.Exit(1)
		}
		compileTimeout = d
	}

	return serverConfig{
		GRPCPort:                    getEnv("GRPC_PORT", "9090"),
		HTTPPort:                    getEnv("HTTP_PORT", ""),
		StorageBackend:              getEnv("STORAGE_BACKEND", "postgres"),
		DBWriteURL:                  dbWriteURL,
		DBReadURL:                   dbReadURL,
		DBMaxConns:                  parseEnvInt("DB_MAX_CONNS", 0),
		DBMinConns:                  parseEnvInt("DB_MIN_CONNS", 0),
		DBMaxConnLifetime:           dbMaxConnLifetime,
		DBMaxConnIdleTime:           dbMaxConnIdleTime,
		DBHealthCheckPeriod:         dbHealthCheckPeriod,
		RedisURL:                    getEnv("REDIS_URL", ""),
		EnableServices:              parseServices(enableServices),
		JWTIssuer:                   getEnv("JWT_ISSUER", ""),
		JWTAudience:                 getEnv("JWT_AUDIENCE", ""),
		JWTLeeway:                   parseEnvDuration("JWT_LEEWAY", 0),
		JWTJWKSURL:                  getEnv("JWT_JWKS_URL", ""),
		LogLevel:                    getEnv("LOG_LEVEL", "info"),
		UsageTrackingEnabled:        getEnv("USAGE_TRACKING_ENABLED", "true") != "false",
		UsageFlushInterval:          flushInterval,
		GRPCMaxRecvMsgBytes:         parseEnvInt("GRPC_MAX_RECV_MSG_BYTES", 0),
		GRPCMaxSendMsgBytes:         parseEnvInt("GRPC_MAX_SEND_MSG_BYTES", 0),
		SchemaMaxFields:             parseEnvInt("SCHEMA_MAX_FIELDS", 10_000),
		SchemaMaxDocBytes:           parseEnvInt("SCHEMA_MAX_DOC_BYTES", 5*1024*1024),
		SchemaMaxRemoveFields:       parseEnvInt("SCHEMA_MAX_REMOVE_FIELDS", 1_000),
		SchemaCompileTimeout:        compileTimeout,
		SchemaMaxRefDepth:           parseEnvInt("SCHEMA_MAX_REF_DEPTH", 64),
		SchemaMaxConcurrentCompiles: parseEnvInt("SCHEMA_MAX_CONCURRENT_COMPILES", 32),
		ConfigMaxListLen:            parseEnvInt("CONFIG_MAX_LIST_LEN", 1_000),
		ConfigMaxDocBytes:           parseEnvInt("CONFIG_MAX_DOC_BYTES", 5*1024*1024),
		ConfigMaxFieldValueBytes:    parseEnvInt("CONFIG_MAX_FIELD_VALUE_BYTES", 1*1024*1024),
		InsecureListen:              getEnv("INSECURE_LISTEN", "") == "1",
		HTTPAllowPlaintext:          getEnv("HTTP_ALLOW_PLAINTEXT", "") == "1",
		TLSCertFile:                 getEnv("TLS_CERT_FILE", ""),
		TLSKeyFile:                  getEnv("TLS_KEY_FILE", ""),
		TLSClientCAFile:             getEnv("TLS_CLIENT_CA_FILE", ""),
		TLSGatewayCAFile:            getEnv("TLS_GATEWAY_CA_FILE", ""),
		TLSGatewayServerName:        getEnv("TLS_GATEWAY_SERVER_NAME", ""),
		TLSGatewayClientCertFile:    getEnv("TLS_GATEWAY_CLIENT_CERT_FILE", ""),
		TLSGatewayClientKeyFile:     getEnv("TLS_GATEWAY_CLIENT_KEY_FILE", ""),
		RateLimitEnabled:            getEnv("RATE_LIMIT_ENABLED", "true") != "false",
		RateLimitAnonRPS:            parseEnvFloat("RATE_LIMIT_ANON_RPS", 10),
		RateLimitAuthedRPS:          parseEnvFloat("RATE_LIMIT_AUTHED_RPS", 100),
		RateLimitSuperAdminRPS:      parseEnvFloat("RATE_LIMIT_SUPERADMIN_RPS", 0),
		RateLimitGlobalRPS:          parseEnvFloat("RATE_LIMIT_GLOBAL_RPS", 0),
		RateLimitPreAuthRPS:         parseEnvFloat("RATE_LIMIT_PREAUTH_RPS", 0),
		RateLimitTrustedProxy:       getEnv("RATE_LIMIT_TRUSTED_PROXY", "") == "1",
		RateLimitBurst:              parseEnvInt("RATE_LIMIT_BURST", 10),
		EnableReflection:            getEnv("ENABLE_REFLECTION", "") == "1",
		EnableUI:                    getEnv("ENABLE_UI", "") == "1",
		GatewayTrustedProxy:         getEnv("DECREE_GATEWAY_TRUSTED_PROXY", "") == "1",
		GRPCDefaultTimeout:          parseEnvDuration("GRPC_DEFAULT_TIMEOUT", 0),
	}
}

// parseEnvInt parses an integer env var. Returns fallback when unset or invalid;
// invalid values exit with an error so misconfiguration is loud, not silent.
func parseEnvInt(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		slog.Error("invalid integer env var", "key", key, "value", raw, "error", err)
		os.Exit(1)
	}
	return v
}

func parseEnvFloat(key string, fallback float64) float64 {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		slog.Error("invalid float env var", "key", key, "value", raw, "error", err)
		os.Exit(1)
	}
	return v
}

// parseEnvDuration parses a Go duration env var. Returns fallback (0 = use pool default) when unset;
// exits on invalid so misconfiguration is loud.
func parseEnvDuration(key string, fallback time.Duration) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		slog.Error("invalid duration env var", "key", key, "value", raw, "error", err)
		os.Exit(1)
	}
	return v
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseServices(s string) []string {
	var services []string
	for _, svc := range strings.Split(s, ",") {
		svc = strings.TrimSpace(svc)
		if svc != "" {
			switch svc {
			case "schema", "config", "audit":
				services = append(services, svc)
			default:
				slog.Error("unknown service", "service", svc)
				os.Exit(1)
			}
		}
	}
	if len(services) == 0 {
		slog.Error("no services enabled")
		os.Exit(1)
	}
	return services
}

func newLogger(level string) *slog.Logger {
	var logLevel slog.Level
	switch strings.ToLower(level) {
	case "debug":
		logLevel = slog.LevelDebug
	case "warn":
		logLevel = slog.LevelWarn
	case "error":
		logLevel = slog.LevelError
	default:
		logLevel = slog.LevelInfo
	}
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel})
	return slog.New(telemetry.NewLogHandler(handler))
}
