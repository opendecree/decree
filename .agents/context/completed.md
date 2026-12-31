# Completed Efforts Archive

Summary of all completed efforts and their key decisions.

---

## Discovery & Design (efforts 00-02)

Core architecture: single Go binary, three gRPC services (Schema, Config, Audit), PostgreSQL (read/write pools) + Redis (cache + pub/sub), specs-first (proto + sqlc), multi-tenant with RBAC, config versioning with delta storage, Apache 2.0.

## Implementation (effort 03)

All core services, auth, validation, OTel, SDKs, CLI, benchmarks, docs, CI. Key decisions: Go 1.24, JWT opt-in, atomic config writes (RunInTx), slug names, TypedValue oneof, strict mode, xxHash checksums, config import modes (merge/replace/defaults), single version number.

## Schema YAML (effort 04)

Syntax v1 with OAS-style constraint naming, full-replace semantics on import, checksum dedup, slug enforcement.

## Instrumentation (effort 05)

Feature-flagged OpenTelemetry: master switch + per-feature trace/metric flags, slog trace correlation, OTel Collector + Jaeger in docker-compose.

## Go SDKs (efforts 06, 06a-c)

Three independently installable modules: configclient (typed reads/writes, snapshots, CAS), adminclient (schema/tenant/audit, auto-pagination), configwatcher (live Value[T] with generics, auto-reconnect). SDKs return native Go types, connection passed in (not owned).

## Field Validation (effort 09)

Null support (TypedValue oneof), constraint validation (factory + per-tenant cache), OAS constraint extensions (exclusiveMin/Max, minLength/maxLength). DB stores strings, xxHash checksums.

## Benchmarks (efforts 10, 10a-b)

Unit (23) + E2E (13): validation 3ns–1.7µs, checksum ~50ns, cache hit 17ns, YAML ~30µs.

## Documentation (effort 11)

protoc-gen-doc (API) + cobra/doc (CLI) + MkDocs Material (site). All markdown, committed, CI-verified. JSON Schema for YAML editor validation.

## CI (effort 12)

Three workflows: ci.yml (PR validation), release.yml (ghcr.io images + release notes with apidiff), main.yml (bleeding edge images + docs deploy). Automated release notes with proto breaking change detection.

## CLI Phase 3 (effort 08)

31 commands: 6 groups (schema, tenant, config, watch, lock, audit) + 5 power tools (diff, docgen, validate, seed, dump) as reusable Go packages in sdk/tools. All packages 90%+ coverage. Offline tools have zero gRPC/proto deps.

## Test Coverage (effort 14)

Raised coverage across all public modules: tools 93-100%, configwatcher 61→91%, adminclient 36→89%, configclient 58→82%, CLI 58→82%. Coverage ratchet prevents regression. Internal 44% (cache/pubsub need Redis mocks).

## In-Memory Storage (effort 15)

In-memory backends for all pluggable interfaces: ConfigCache, Publisher/Subscriber, audit/schema/config Stores. Enables tests without Docker. sync.RWMutex, no external deps, auto-incrementing IDs. Coverage +8%.

## Go Public (effort 13 — partial)

Completed: secret scan (clean), LICENSE verified, README review + badges, module paths confirmed, git history cleaned, GitHub settings, repo flipped to public, v0.1.0 tagged (all submodules), branch protection, issue templates, SECURITY.md, Code of Conduct, GitHub Discussions, CI fixed. Remaining: pre-launch items (see effort 13).

## REST/HTTP Gateway (effort 16)

grpc-gateway embedded in server binary. google.api.http annotations on all 32 RPCs. Swagger UI at /docs. OpenAPI spec generated and embedded. Opt-in via HTTP_PORT env var. Auth headers forwarded from HTTP to gRPC metadata. 94.9% server coverage.

## Schema YAML Enrichment (effort 20)

OAS-inspired metadata: schema-level info block (title, author, contact, labels), field-level metadata (title, example, examples, externalDocs, tags, format, readOnly, writeOnce, sensitive). 4 new proto messages, all optional, backward compatible.

## Additional Items (v0.3.0 cycle)

- **BSR proto publishing** — buf.build/opendecree/decree, auto-push on release tags
- **In-memory storage wiring** — STORAGE_BACKEND=memory, zero-dep evaluation mode, validator store adapter
- **GitHub Project** — roadmap board with issues from efforts, CI auto-add workflow
- **Shell completion** — bash/zsh/fish/powershell via cobra, flag value hints for --output/--role/--mode
- **Helm chart** — deploy/helm/decree with full env var support, secrets, ingress, OTel, health probes
- **Goreleaser** — cross-platform binaries (server: linux/mac, CLI: linux/mac/windows, amd64/arm64)
- **Man pages** — 43 pages via cobra/doc, Long descriptions for parent commands
- **Docker layer caching** — GHA cache for main.yml and release.yml image builds
- **configclient retry** — generic retry[T] with exponential backoff + jitter, opt-in via WithRetry()

## Python SDK (effort 18)

`opendecree` on PyPI (v0.1.0). Separate repo `opendecree/decree-python`. ConfigClient (sync + async) with @overload typed get(), ConfigWatcher with WatchedField[T] (.value, on_change, changes()). Error hierarchy, retry with backoff, auth metadata, version compatibility. 171 tests, 97% coverage, 95% floor. Docs, governance, OIDC publishing.

## TypeScript SDK (effort 23)

`@opendecree/sdk` on npm (v0.1.0). Separate repo `opendecree/decree-typescript`. ESM-only, async-only, Node 20+. ConfigClient with overloaded get() via runtime converters (Number, Boolean, String). ConfigWatcher with WatchedField<T> (EventEmitter, async iteration). Symbol.dispose support. @grpc/grpc-js + buf/ts-proto. Biome + vitest. 139 tests, 98% coverage, 95% floor. OIDC trusted publishing.

## Multi-Tenant Auth (effort 24)

Claims.TenantID (string) → Claims.TenantIDs ([]string). JWT: `tenant_ids` array. Metadata: comma-separated `x-tenant-id`. auth.CheckTenantAccess(ctx, tenantID) on all Schema + Config service methods. auth.AllowedTenantIDs(ctx) for ListTenants filtering pushed to store layer (SQL WHERE id = ANY) for correct pagination. No auth context = permissive (tests, internal calls).

## Multi-Language SDKs (effort 18-multi-lang)

Tracking effort for Python + TypeScript SDKs. Both shipped — see efforts 18 (Python) and 23 (TypeScript) above.

## Schema Enrichment Persistence (effort 20 follow-up)

Tags, title, example, examples, external_docs, format, read_only, write_once, sensitive persisted through full storage chain: DB migration, SQL queries, sqlc codegen, domain types, store params, PG/memory store adapters, service layer, proto conversion. Proto comments clarified name vs title semantics.

## Docs Diagrams (effort 26)

Phase 1 complete: replaced 5 ASCII diagrams with Mermaid. Phase 2 skipped (not needed). Phase 3 (nice-to-have) remains open (#104).

## Cache Overflow Fix (#107)

MemoryCache: bounded to 10k entries, evicts expired first then oldest, background sweep. ValidatorCache: bounded to 1k tenants, evicts oldest. Redis: docker-compose maxmemory 128mb + allkeys-lru.

## SDK Examples — Go (#120)

8 runnable examples in `examples/`: quickstart, feature-flags, live-config, multi-tenant, optimistic-concurrency, schema-lifecycle, environment-bootstrap, config-validation. Each is a standalone Go module with main.go, test, and README. Shared seed YAML + setup program. `make examples` runs full lifecycle in Docker. Tests use `//go:build example` tag.

## SDK Examples — Python (#121)

5 examples in decree-python `examples/`: quickstart (sync context manager, typed get), async-client (AsyncConfigClient, asyncio.gather), live-config (ConfigWatcher, @on_change decorator, changes() iterator), fastapi-integration (AsyncConfigWatcher as lifespan dependency), error-handling (RetryConfig, nullable, error hierarchy). Shared seed YAML + setup script. CI job compile-checks examples against installed SDK.

## SDK Examples — TypeScript (#122)

4 examples in decree-typescript `examples/`: quickstart (type converters Number/Boolean, try/finally), live-config (ConfigWatcher, EventEmitter .on('change'), for await...of), nextjs-integration (singleton watcher pattern for server-side config), error-handling (RetryConfig, nullable, instanceof narrowing). Shared tsconfig + package.json. CI job typechecks examples.

SDK Examples milestone: 3/4 complete (#123 decree-demos remains).

## Docs Restructure + Skills

Moved general developer docs out of `.agents/` to standard locations: checklists → `docs/development/checklists.md`, threat model → `docs/development/threat-model.md`. `.agents/` now holds only AI-specific context (completed.md, active design briefs). Added `.agents/README.md`.

New Claude Code skills: `/before-pr` (PR checklist), `/merge` (merge + cleanup), `/issues` (project-wide issue list by size), `/issue` (create with labels/repo routing). Updated existing skills for multi-repo project.

## Cross-Repo Alignment

Labels aligned across decree, decree-python, decree-typescript, decree-ui (14 common labels, size S/M/L with descriptions). `admin-gui` label renamed to `decree-ui`. Project auto-add workflow (`project.yml`) added to all 4 repos — new issues/PRs auto-appear on OpenDecree Roadmap board. Admin GUI issues #131, #128, #126 moved from decree to decree-ui. CI improvement issues created (12 total: hardening, performance, readability × 4 repos).

## Context-Carried Log Fields (#239)

`telemetry.NewLogHandler` extended to inject `tenant_id`, `actor`, and `request_id` from context into every slog record. New `telemetry.WithLogFields(ctx, tenantID, actor, requestID)` stores the values. New `server.logFieldsUnaryInterceptor` / `logFieldsStreamInterceptor` run after auth, pull `auth.Claims` from context, and call `WithLogFields` with a fresh UUID v4 `request_id`. Handler now always applied (not gated on OTel). Stdlib only.

## Seed Decoupling (#137, #140)

`decree seed <file>` dispatches on which top-level sections are present (schema-only / tenant-only / schema+tenant / config-only / combined). Config-only files name the target schema via `tenant.schema`; `tenant.schema_version` omitted → latest published version resolved client-side via new `adminclient.GetLatestPublishedSchemaVersion` (walks backward past drafts). Re-seeding identical content is now a no-op on both axes — `ImportConfig` returning `AlreadyExists` is treated as a skip instead of erroring. Tenant-schema mismatches in config-only mode error out rather than silently re-binding. Combined envelope preserved byte-for-byte. Design brief: `.agents/context/seed-decoupling.md`.

## Security Hardening (alpha.2 cycle)

Seven attack surfaces addressed from the 2026-04-30 pre-release audit:

- **TLS-by-default (#230)** — gRPC + gateway enforce TLS; `INSECURE_LISTEN=1` required to opt out. Cert auto-generated if not provided.
- **Panic recovery (#229)** — unary + stream `panicRecoveryInterceptor` converts panics to `codes.Internal`, logs stack trace; server stays up.
- **Rate limiting (#216 / #267)** — per-tenant + per-method in-process token-bucket via `golang.org/x/time/rate`. Health check exempt. `OTEL_METRICS_RATE_LIMIT` OTel counter. `Limiter` interface for future Redis backend. LRU-capped at 100k buckets via `WithMaxBuckets` (#287).
- **Validation limits (#217 / #254 / #256)** — `schema.Limits{MaxFields, MaxDocBytes}` blocks oversized imports at `CreateSchema`/`ImportSchema`. JSON-Schema compile has a configurable timeout + recursive-depth pre-scan to prevent ReDoS.
- **Audit tenant access (#207 / #209)** — `GetAuditLog` / `ListAuditLogs` enforce `auth.CheckTenantAccess`; superadmin bypass preserved.
- **Metadata bounds (#260)** — `x-tenant-id`, `x-subject`, and `x-role` headers capped in length; malformed values return `codes.Unauthenticated` with a safe error message.
- **gRPC message size limits (#212 / #226)** — `WithMaxRecvMsgBytes` / `WithMaxSendMsgBytes` on both server and gateway; default 4 MB, configurable via env.

**Pluggable Guard chain (#269 / #270)** — `authz.Guard` interface + `ChainGuard` replaces ad-hoc per-method checks. `resolveTenantWithAccess` and `errToStatus` extracted from all three service packages into shared helpers.

**Supply chain (#266 / #227)** — Docker image and Go binary artifact attestations (Sigstore/SLSA) via GitHub Actions. All base images digest-pinned; non-trusted Actions SHA-pinned. `scripts/check-supply-chain-pins.sh` enforced in CI.

**Helm hardening (#261)** — resource requests/limits, `NetworkPolicy` template, `imagePullPolicy: Always` for non-digest refs.

## Schema Publishing (alpha.2 cycle)

Meta-schemas published to `schemas.opendecree.dev` via GitHub Pages (#263). The `schema-spec.md` design brief documents the schema YAML format and versioning contract for tooling authors.

## Functional Options Refactor (alpha.2 cycle)

All seven top-level constructors migrated from positional config structs to `With...()` functional options. Required args stay positional; only optional knobs become options. Covered by MIGRATION.md (#275/#323).

- **#235** — `server.New` + `server.NewGateway`: `WithLogger`, `WithEnableServices`, `WithGRPCServerOptions`, `WithMaxRecvMsgBytes`, `WithMaxSendMsgBytes`, `WithTLS`, `WithInsecure`
- **#236** — `audit.NewUsageRecorder` + `auth.NewInterceptor`: `WithFlushInterval`, `WithLogger` (RecorderConfig struct removed)
- **#249** — `config.NewService` + `adminclient.New`: `WithLogger`, `WithPageSize`, `WithTimeout`
- **#254** — `schema.NewService`: `WithLogger`, `WithLimits`

## v0.10.0-alpha.2 P0 Blockers (#275, #279–#284)

Seven P0 issues cleared to unblock the alpha.2 milestone:

- **#275 / #323** — `MIGRATION.md`: before/after for all 7 constructors that moved optional args to functional options (`server.New`, `server.NewGateway`, `audit.NewUsageRecorder`, `auth.NewInterceptor`, `config.NewService`, `adminclient.New`, `schema.NewService`).
- **#279 / #326** — Removed local `validUUID` regex in `internal/schema/service.go`; all 4 call sites now use `domain.IsUUID`.
- **#280 / #322** — `internal/ratelimit/interceptor_test.go`: `fakeStream` struct + `invokeStream` helper + 5 stream tests; coverage 81.9→84.5%.
- **#281 / #324** — `internal/validation/json_schema_test.go`: `TestNewJSONSchemaValidator_CompileTimeoutFires` using 1 ns timeout (goroutine startup > 1 ns, so timer wins the select race deterministically).
- **#282 / #327** — `e2e/ratelimit_test.go`: `burstUntilExhausted` helper + 3 e2e tests (ExhaustsAuthedBucket, PerTenantIsolation, PerMethodIsolation).
- **#283 / #328** — `e2e/validation_limits_test.go`: 3 tests (MaxFieldsRejected, MaxFieldsAtLimitAccepted, MaxDocBytesRejected). Docker-compose caps lowered to `SCHEMA_MAX_FIELDS=100` / `SCHEMA_MAX_DOC_BYTES=4096`. Note: tests use `errors.Is(err, adminclient.ErrInvalidArgument)` — not `status.Code()` — because `grpctransport.mapAdminError` wraps gRPC status errors into Go sentinel errors.
- **#284 / #325** — `cmd/server/options.go`: `buildServerOptions` / `buildGatewayOptions` return decision structs (`serverOptionsBuild`, `gatewayOptionsBuild`) with boolean flags (`UseTLS`, `UseInsecure`, `HasRateLimiter`) so option wiring can be unit-tested without inspecting opaque closures. 7 tests in `cmd/server/options_test.go`.
- **Bonus / #329** — Pinned `manPageDate = time.Date(2026, 1, 1, ...)` in `cmd/decree/gendocs.go` to stop cobra/doc embedding the build-time month in man page `.TH` headers (was causing CI docs-check to fail on the 1st of each month).

## Tamper-Evident Audit Chain (#218)

SHA-256 hash chain over `audit_write_log` closes the silently-rewritable history gap (P1 security finding).

- **Chain fields** — `object_kind` (CHECK constraint: field/schema/tenant/lock), `previous_hash`, `entry_hash` added via migration 002. Each entry's hash covers `previous_hash|id|tenant_id|actor|action|object_kind|created_at`. NULL tenant_id allowed for schema-level (global) entries.
- **Immutability trigger** — PL/pgSQL trigger rejects UPDATE/DELETE on rows older than 60 seconds. 60-second grace window allows test teardown. `-- +goose StatementBegin/End` required to prevent goose from splitting function body on semicolons.
- **Hash computation** — `internal/audit/chain.go`: `ComputeEntryHash(ChainInput)` uses `sha256.New` + `fmt.Fprintf` (errcheck: `_, _ =`). `GetLastAuditHashForTenant` query fetches the latest `entry_hash` for chaining at write time.
- **Chain propagation** — `config/store_pg.go` and `schema/store_pg.go` both call `GetLastAuditHashForTenant` inside their write transactions and pass `PreviousHash`/`EntryHash` to `InsertAuditWriteLog`.
- **Audit coverage** — schema (create/update/delete/publish/import), tenant (create/update/delete), and lock (lock/unlock) mutations now all write audit entries with correct `object_kind`.
- **VerifyChain RPC** — new gRPC method `VerifyChain` (proto + generated stubs). Server handler in `internal/audit/service.go`: per-tenant (resolve + access check) or global chain (superadmin only). `internal/audit/verify.go`: fetches ordered entries, recomputes each hash, reports breaks. CLI: `decree audit verify [--tenant <id>]`. Client-side: `adminclient.VerifyChain` + `computeClientHash`.
- **Bug fixed** — `schema/service.go` `RunInTx` error handlers were converting all errors to `codes.Internal`, swallowing `codes.InvalidArgument` validation errors from `createFieldsOn`. Fixed by checking `status.FromError(err)` and propagating gRPC status errors directly.

## Stress Tests (#27–#29)

Separate `stress/` Go module (`github.com/opendecree/decree/stress`, build tag `stress`) with three test files:
- **cache_test.go** — `BenchmarkManyTenants_GetAll`, `BenchmarkManyFields_GetAll`, `BenchmarkRapidInvalidation`, `TestCacheEviction` (concurrent readers + writers, asserts zero errors and zero empty reads).
- **connection_test.go** — `TestConnectionPool_ConcurrentLoad`, `TestConnectionPool_LeakDetection`, `BenchmarkConcurrentGetAll`, `BenchmarkLargePayload_GetAll`, `BenchmarkBulkTenants_List`, `TestLargeSchema_CreateAndFetch`, `TestLargePayload_SetAndGet`.
- **memory_test.go** — `TestMemoryGrowth_BoundedUnderLoad`, `TestGoroutineLeak`, `TestConcurrentTenants_Isolation`, `BenchmarkMemoryGrowth_Sustained`. Heap snapshot via pprof.

`testing.Short()` halves counts/durations for CI. `testing.TB` shared helpers. `CI=true make stress` injects `-short`. New `stress` CI job in `ci.yml` (20 min timeout, `needs: [tools, changes]`).

## Admin GUI Embed (#24)

`internal/ui/` package with `//go:embed dist` exposes `ui.FS`. Placeholder `dist/index.html` committed; real assets copied by `make ui` (runs `npm ci + npm run build` in `../decree-ui`, copies output into `dist/`). Built `assets/` directory excluded from git.

`server.WithUI(fs.FS)` option adds SPA handler at `/admin/` with client-side routing fallback (`spaHandler`). `top` ServeMux created when either `openAPISpec` or `uiFS` is present. `ENABLE_UI=1` env var activates it; `fs.Sub(ui.FS, "dist")` resolves the subpath before passing to the option. `gatewayOptionsBuild.HasUI` bool for testability. Two new unit tests (`TestBuildGatewayOptions_UIWired`, `TestBuildGatewayOptions_UIAbsent`).

## Cache: Stale-Read Window Fix + Schema Version in Cache Key (#431)

Two bugs fixed together:

- **Double invalidation** — `cache.Invalidate(ctx, tenantID)` now fires *before* `RunInTx` (pre-commit) and again after the tx commits (existing post-commit). The pre-commit call closes the stale-read window where a `GetConfig` reader could observe committed data while the cache still holds the pre-write value.
- **Schema version in cache key** — `ConfigCache.Get/Set` now take `schemaVersion int32`. Cache key is `config:{tenantID}:v{configVersion}:sv{schemaVersion}`. Schema changes (e.g. a field becoming sensitive) now cause a cache miss rather than serving stale redacted/unredacted values. Requires `GetTenantByID` in the `GetConfig` fan-out (parallel with `GetLatestConfigVersion`) to provide `SchemaVersion` without an extra sequential call.
- **Regression test** — `TestSetField_PreCommitInvalidationClosesStaleWindow` asserts `Invalidate` is called exactly twice per successful `SetField`.

Pre-commit invalidation fires on all four write paths: `SetField`, `SetFields`, `RollbackToVersion`, `ImportConfig`.

## Connected In-Memory Stores

`internal/memstore.New()` connects the schema, config and audit memory stores so they act like one database: config reads tenants, schemas and field locks from the schema store, new tenants' default values go to the config store, and all audit entries go to the audit store. `RunInTx` on the schema and config stores holds a lock for the whole transaction. Always wire `STORAGE_BACKEND=memory` and tests of the full stack through this package; stores created on their own do not see each other's data. The audit store gets a tenant's schema fields from the schema store for `GetUnusedFields`; an audit store created on its own returns an error for that call.

## Per-Call Default Timeout (#458)

`server.WithDefaultTimeout(d time.Duration)` option adds a server-side deadline interceptor. When a client sends no deadline, the interceptor wraps the context with `context.WithTimeout(ctx, d)` before passing it to the handler chain. Existing client deadlines are left untouched. Enabled via `GRPC_DEFAULT_TIMEOUT` env var (e.g. `30s`); zero value disables. Interceptor runs immediately after the recovery interceptor so the deadline covers auth, rate limiting, and all handlers. `timeoutStream` wraps `grpc.ServerStream` with the deadline context for streaming RPCs.

## decree-ui: Beta Readiness Milestone (9 issues, closed 2026-05-31)

All 9 issues in the decree-ui "Beta Readiness" milestone shipped. Key work:

- **Layout modes** — `full`, `single-tenant`, `single-schema`, `config-only`, `embed` modes. Each selects a different shell (Layout with sidebar, ConfigOnlyLayout header-only, EmbedLayout chrome-free). `LAYOUT_MODE` + `TENANT_ID` env vars control behavior at runtime via Docker entrypoint injection (`window.__DECREE_UI_CONFIG__`).
- **Config-only mode** (#11) — header-only layout for non-technical admins. Landing page IS the config editor. No sidebar, no nav chrome. `VITE_HIDE_DEBUG` hides the auth bar.
- **Single-tenant UX polish** (#13) — sidebar shows contextual nav (Config, History, Audit Log, Usage); no Home link; no "Back to tenants" breadcrumb; landing page redirects to config editor. Sidebar footer shows version number, Docs link, and "Powered by OpenDecree". Field descriptions prominent, paths secondary, type badges neutral gray in product modes (`single-tenant` / `config-only`).
- **TypedInput** — per-type inputs (bool toggle, URL, duration, JSON textarea, numeric, string). Constraints displayed as tooltips.
- **Field locking** — lock/unlock buttons with visual indicator; locked fields disabled in edit mode.
- **Config history + rollback** — SlideOver panel, version list, one-click rollback with confirmation.
- **Pending changes bar** — sticky bottom bar with field-level undo, description field, apply/reset.
- **Audit log + usage pages** — per-tenant audit trail and usage stats pages.
- **TENANT_ID_FILE / SCHEMA_ID_FILE** (#74) — file-based ID injection for Docker Compose demos where IDs are written dynamically by a seed container.
- **Playwright e2e tests** — full stack test against Docker Compose (config edit, rollback, dark mode, history).
- **`__APP_VERSION__`** — Vite `define` injects `package.json` version at build time; exposed in sidebar footer.

## decree: Beta Readiness Milestone (207 issues, 367 closed incl. PRs, closed 2026-06-22)

Findings from a beta-readiness audit across server, SDK, CLI, and docs. Landed in waves over several weeks; last issue closed was #910 (CLI: `RunE` errors silently swallowed — `main()` now prints to stderr before `os.Exit`). Breakdown by label: server 100, sdk 71, cli 20, docs 17 (overlapping with the above).

Key themes:

- **Server hardening** — enforcement gaps closed: `read_only`/`write_once` schema attributes, checksum coverage of sensitive/readOnly/writeOnce flags, ReDoS regex-length cap, tenant-admin permission boundary (can delete/rename own tenant but not create), `Subscribe` swallowed version errors and duplicate-delivered events, validation failing open on malformed `json_schema`/regex constraints, import `DEFAULTS` mode N+1 round-trips, `stringToTypedValue` silent parse-error swallowing.
- **SDK polish** — per-module low-severity cleanup pass (tools, grpctransport, configwatcher, adminclient, configclient); coverage gaps closed in `tools/seed` and `tools/validate` (uint64/precision/malformed-type/error-path cases); `grpctransport` dedup of `applyAuth` boilerplate (was duplicated across 31 methods) and fixed `ResourceExhausted` retry-after hint loss; `tools/validate` integer-precision loss via float64 fixed.
- **CLI cleanup** — silenced-error fix (#910, this session), `os.Exit` calls moved out of `RunE`, required-flag validation moved to cobra, redundant `schema create`/`schema import` overlap, duplicate schema-YAML struct definitions, stdout/stderr routing for machine-readable output, `--wait` hook firing on offline commands.
- **Docs accuracy sweep** — wrong documented defaults (auth.md role default, CEL validation status), missing ~12 server env vars in configuration.md, broken CLI reference nav, non-compiling Go SDK examples, Docker Compose quickstart fixed (migrate step needed the tools image).

Milestone closed 2026-06-22 with 0 open issues remaining.
