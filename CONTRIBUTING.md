# Contributing to OpenDecree

Thank you for your interest in contributing! This guide covers how to set up your development environment, build, test, and submit changes.

## Prerequisites

- **Go** (1.26+)
- **Docker** and **Docker Compose**
- **Make**

That's it. All other tools (buf, sqlc, goose, protoc plugins) run inside Docker — no local installation needed.

## Getting Started

```bash
# Clone the repository
git clone https://github.com/opendecree/decree.git
cd decree

# Generate code from protobuf and SQL specs
make generate

# Run tests
make test

# Build the server and CLI
make build
```

## Development Cycle

The development workflow follows a specs-first approach:

```
modify specs → generate code → test → lint → build → deploy → e2e test
```

### Makefile Targets

| Target | Description | Runs in |
|--------|------------|---------|
| `make all` | generate, lint, test, build | Mixed |
| `make generate` | Generate Go code from protobuf (buf) and SQL (sqlc) | Docker |
| `make build` | Build service + CLI binaries to `bin/` | Local |
| `make test` | Run unit tests across all modules | Local |
| `make lint` | Run golangci-lint, buf lint, buf breaking | Mixed |
| `make pre-commit` | Full before-commit checks (build, vet, format, lint, test, coverage) | Local |
| `make e2e` | End-to-end tests (docker compose lifecycle) | Docker |
| `make examples` | Run SDK examples (docker compose lifecycle) | Docker |
| `make docs` | Generate all documentation (API + CLI + man pages) | Mixed |
| `make image` | Build the Docker image | Docker |
| `make migrate` | Run database migrations | Docker |
| `make validate-meta-schemas` | Validate canonical `*.decree.schema.yaml` and `*.decree.config.yaml` files against the v0.1.0 meta-schemas under `schemas/v0.1.0/` (requires `pip install jsonschema PyYAML`) | Local |
| `make bench` | Run unit benchmarks | Local |
| `make bench-e2e` | Run e2e benchmarks against docker stack | Docker |
| `make clean` | Remove build artifacts and generated code | Mixed |

### Specs-First Workflow

1. **Protobuf** — edit `.proto` files under `proto/centralconfig/v1/`, then run `make generate`
2. **SQL queries** — edit `.sql` files under `db/queries/`, then run `make generate`
3. **Migrations** — edit `db/migrations/00001_baseline.sql` (pre-production, single squashed migration)

Generated code is **checked into git** — `go build` works immediately after cloning. Run `make generate` after modifying proto or SQL specs.

## Project Structure

The project uses a Go workspace (`go.work`) with multiple modules:

```
go.work                  # Go workspace definition
go.mod                   # Server module (cmd/server + internal/)

cmd/
├── server/              # Service entry point
└── decree/              # CLI tool (own module: cmd/decree/go.mod)

proto/                   # Protobuf definitions (API source of truth)
api/                     # Generated proto Go code (own module: api/go.mod)
db/
├── queries/             # SQL queries (DB source of truth)
└── migrations/          # goose migrations

internal/
├── server/              # gRPC server setup, interceptors
├── schema/              # SchemaService implementation
├── config/              # ConfigService implementation
├── audit/               # AuditService implementation
├── auth/                # JWT + metadata auth
├── validation/          # Field constraint validation (factory + cache)
├── pubsub/              # Change propagation (Redis impl behind interface)
├── cache/               # Config cache (Redis impl behind interface)
├── storage/             # DB layer + sqlc generated code
└── telemetry/           # OpenTelemetry providers, metrics, slog handler

sdk/
├── configclient/        # Config read/write SDK (own module)
├── adminclient/         # Admin operations SDK (own module)
├── configwatcher/       # Live typed values SDK (own module)
├── tools/               # Power tools: diff, docgen, validate, seed, dump (own module)
└── contrib/             # SDK framework adapters: viper, koanf, envconfig (own modules)

e2e/                     # End-to-end tests (own module: e2e/go.mod)
build/                   # Dockerfiles (service + tools)
deploy/
├── helm/                # Helm chart
└── otel-collector.yaml  # OTel Collector config for local dev
contrib/
└── decree-docs/         # Standalone schema docs generator (own module)
```

### Module Layout

| Module | Path | Purpose |
|--------|------|---------|
| Server | `.` | Service binary + internal packages |
| API | `api/` | Generated proto stubs (lightweight deps) |
| CLI | `cmd/decree/` | CLI binary (depends on SDKs, not internals) |
| Tools | `sdk/tools/` | Reusable power tools (diff, docgen, validate, seed, dump) |
| configclient | `sdk/configclient/` | Runtime config read/write SDK |
| adminclient | `sdk/adminclient/` | Admin management SDK |
| configwatcher | `sdk/configwatcher/` | Live typed values SDK |
| E2E | `e2e/` | End-to-end tests (depends on SDKs) |

Modules are independent — `go install .../cmd/decree@latest` pulls only CLI deps, not server internals.

## Running Locally

### Start dependencies

```bash
docker compose up -d postgres redis
```

### Run migrations

```bash
make migrate
```

### Run the service

```bash
make build
DB_WRITE_URL="postgres://centralconfig:localdev@localhost:5432/centralconfig?sslmode=disable" \
DB_READ_URL="postgres://centralconfig:localdev@localhost:5432/centralconfig?sslmode=disable" \
REDIS_URL="redis://localhost:6379" \
./bin/decree
```

No JWT setup needed — the service defaults to metadata-based auth. Pass `x-subject` in gRPC metadata.

### Run the full stack (service in Docker)

```bash
docker compose up -d --wait service
```

## Testing

### Unit Tests

```bash
make test
```

Unit tests use testify for assertions and mock interfaces for dependencies (storage, cache, pubsub). ~1.2 seconds for the full suite.

### End-to-End Tests

```bash
make e2e
```

Builds the server image from your working tree, starts PostgreSQL, Redis, and the service via Docker Compose, runs e2e tests against the running service, and tears everything down. To test an existing image instead, set `SERVICE_IMAGE`.

E2e tests are split by domain:
- `schema_test.go` — schema lifecycle, YAML export/import
- `config_test.go` — full config flow, versioning, locks, audit
- `typed_test.go` — typed values, null handling
- `validation_test.go` — constraint enforcement, strict mode
- `stream_test.go` — gRPC subscription streaming
- `errors_test.go` — error cases and sentinel errors

### Benchmarks

```bash
# Unit benchmarks
make bench

# E2E benchmarks (against docker stack)
make bench-e2e
```

## Database Migrations

Migrations live in `db/migrations/` and are applied by [goose](https://github.com/pressly/goose).

### Index convention

`CREATE INDEX` (blocking) holds an `ACCESS EXCLUSIVE` lock for the full build duration, blocking all writes. Always use `CREATE INDEX CONCURRENTLY` for any index added against a table that may already contain data.

Because `CREATE INDEX CONCURRENTLY` cannot run inside a transaction, every migration that creates an index must opt out of the goose transaction wrapper:

```sql
-- +goose NO TRANSACTION

-- +goose Up
CREATE INDEX CONCURRENTLY idx_foo_bar ON foo(bar);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_foo_bar;
```

**Exception:** indexes created in the initial schema migration (on an empty table) may use plain `CREATE INDEX`. Annotate each such line with `-- decree:index-lock-ok <reason>` to suppress the lint check.

`make lint` (via `make lint-migrations`) enforces this convention. The script `scripts/check-concurrent-indexes.sh` can also be run standalone.

## Code Style

- Follow standard Go conventions
- Run `make lint` before submitting — it runs golangci-lint with the project's configuration
- Proto files are linted with `buf lint` and checked for breaking changes with `buf breaking`
- All public SDK methods must have godoc comments (docs will be generated)

### gRPC Handler Auth Convention

Every non-public gRPC handler must call `auth.MustHaveClaims(ctx)` as its first statement. This is a defense-in-depth guard — it catches cases where the auth interceptor is bypassed (e.g., internal callers, future test helpers, new interceptor chains).

```go
func (s *Service) GetFoo(ctx context.Context, req *pb.GetFooRequest) (*pb.GetFooResponse, error) {
    if err := auth.MustHaveClaims(ctx); err != nil {
        return nil, err
    }
    // ... rest of handler
}
```

The only exemptions are RPCs explicitly documented as unauthenticated in the proto (currently `GetServerInfo` and the standard gRPC `Health` service). Exemptions are maintained in the `allowlist` map in `internal/authcheck/authcheck_test.go`, which is a CI-enforced AST scan that will fail the build if a handler is missing the call.

## Submitting Changes

1. Fork the repository
2. Create a feature branch from `main`
3. Make your changes following the specs-first workflow
4. Ensure `make all` passes (generate, lint, test, build)
5. Open a pull request against `main`

## Development Resources

- **[Development Checklists](docs/development/checklists.md)** — before commit, before PR, after merge, and release checklists
- **[Threat Model](docs/development/threat-model.md)** — security threat model and known concerns
- **[Server Configuration](docs/server/configuration.md)** — environment variables and deployment config
- **[API Reference](docs/api/)** — gRPC API documentation and OpenAPI spec

## License

By contributing, you agree that your contributions will be licensed under the Apache License 2.0.
