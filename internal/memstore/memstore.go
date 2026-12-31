// Package memstore connects the in-memory schema, config and audit stores, so
// that they behave like the single PostgreSQL database they stand in for.
package memstore

import (
	"context"

	"github.com/opendecree/decree/internal/audit"
	"github.com/opendecree/decree/internal/config"
	"github.com/opendecree/decree/internal/schema"
	"github.com/opendecree/decree/internal/storage/domain"
	"github.com/opendecree/decree/internal/validation"
)

// Stores holds in-memory stores that see each other's data.
type Stores struct {
	Schema *schema.MemoryStore
	Config *config.MemoryStore
	Audit  *audit.MemoryStore
}

// New creates empty, connected stores:
//   - config reads tenants, schemas and field locks from the schema store
//   - the schema store writes a new tenant's default values to the config store
//   - both write their audit entries to the audit store
func New() *Stores {
	s := &Stores{Audit: audit.NewMemoryStore()}
	s.Schema = schema.NewMemoryStore(
		schema.WithMemoryAuditStore(s.Audit),
		schema.WithMemoryConfigSeeder(func(ctx context.Context, arg schema.SeedTenantConfigParams) error {
			return s.Config.SeedTenantConfig(ctx, arg)
		}),
	)
	s.Config = config.NewMemoryStore(
		config.WithMemorySchemaStore(s.Schema),
		config.WithMemoryAuditStore(s.Audit),
	)
	return s
}

// ValidationStore returns the tenant and schema lookups the validator needs.
func (s *Stores) ValidationStore() validation.Store {
	return &validation.SchemaStoreAdapter{
		GetTenantByIDFn: s.Schema.GetTenantByID,
		GetSchemaVersionFn: func(ctx context.Context, schemaID string, version int32) (domain.SchemaVersion, error) {
			return s.Schema.GetSchemaVersion(ctx, schema.GetSchemaVersionParams{SchemaID: schemaID, Version: version})
		},
		GetSchemaFieldsFn: s.Schema.GetSchemaFields,
	}
}
