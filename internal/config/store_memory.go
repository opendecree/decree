package config

import (
	"context"
	"crypto/rand"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/opendecree/decree/internal/audit"
	"github.com/opendecree/decree/internal/schema"
	"github.com/opendecree/decree/internal/storage/domain"
)

// MemoryStore implements Store using in-memory maps.
// Safe for concurrent use. Transactions are serialized via mutex.
type MemoryStore struct {
	txMu sync.Mutex // held for a whole transaction, so that none overwrites another
	mu   sync.RWMutex

	schemaStore *schema.MemoryStore // optional, see WithMemorySchemaStore
	auditStore  *audit.MemoryStore  // optional, see WithMemoryAuditStore

	configVersions map[string]domain.ConfigVersion     // id → version
	configValues   map[string][]domain.ConfigValue     // configVersionID → values
	tenants        map[string]domain.Tenant            // id → tenant
	schemaVersions map[string]domain.SchemaVersion     // compositeKey → version
	schemaFields   map[string][]domain.SchemaField     // schemaVersionID → fields
	fieldLocks     map[string][]domain.TenantFieldLock // tenantID → locks
	auditLog       []auditEntry
}

type auditEntry struct {
	params    InsertAuditWriteLogParams
	createdAt time.Time
}

// MemoryOption configures a MemoryStore.
type MemoryOption func(*MemoryStore)

// WithMemorySchemaStore reads tenants, schemas and field locks from m, where the
// schema service writes them. By default the store only knows what was set with
// SetTenant, SetSchemaVersion and SetSchemaFields.
func WithMemorySchemaStore(m *schema.MemoryStore) MemoryOption {
	return func(s *MemoryStore) { s.schemaStore = m }
}

// WithMemoryAuditStore sends audit entries to a, where the audit service can
// read them. By default the store keeps them to itself.
func WithMemoryAuditStore(a *audit.MemoryStore) MemoryOption {
	return func(s *MemoryStore) { s.auditStore = a }
}

// NewMemoryStore creates a new in-memory config store.
func NewMemoryStore(opts ...MemoryOption) *MemoryStore {
	s := &MemoryStore{
		configVersions: make(map[string]domain.ConfigVersion),
		configValues:   make(map[string][]domain.ConfigValue),
		tenants:        make(map[string]domain.Tenant),
		schemaVersions: make(map[string]domain.SchemaVersion),
		schemaFields:   make(map[string][]domain.SchemaField),
		fieldLocks:     make(map[string][]domain.TenantFieldLock),
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

func (s *MemoryStore) nextID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (s *MemoryStore) RunInTx(ctx context.Context, fn func(Store) error) error {
	s.txMu.Lock()
	defer s.txMu.Unlock()

	// Clone current state into a temporary store.
	s.mu.Lock()
	tmp := s.clone()
	s.mu.Unlock()

	if err := fn(tmp); err != nil {
		return err // discard tmp — rollback
	}
	if s.auditStore != nil {
		for _, e := range tmp.auditLog {
			if err := s.auditStore.InsertAuditWriteLog(ctx, audit.InsertAuditWriteLogParams(e.params)); err != nil {
				return err
			}
		}
		tmp.auditLog = nil
	}

	// Commit: atomically swap tmp's state into s.
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mergeFrom(tmp)
	return nil
}

// clone returns a shallow copy of s with all map fields deep-copied.
// Caller must hold s.mu before calling.
func (s *MemoryStore) clone() *MemoryStore {
	tmp := &MemoryStore{
		schemaStore:    s.schemaStore,
		configVersions: make(map[string]domain.ConfigVersion, len(s.configVersions)),
		configValues:   make(map[string][]domain.ConfigValue, len(s.configValues)),
		tenants:        make(map[string]domain.Tenant, len(s.tenants)),
		schemaVersions: make(map[string]domain.SchemaVersion, len(s.schemaVersions)),
		schemaFields:   make(map[string][]domain.SchemaField, len(s.schemaFields)),
		fieldLocks:     make(map[string][]domain.TenantFieldLock, len(s.fieldLocks)),
		auditLog:       make([]auditEntry, len(s.auditLog)),
	}
	for k, v := range s.configVersions {
		tmp.configVersions[k] = v
	}
	for k, vs := range s.configValues {
		cp := make([]domain.ConfigValue, len(vs))
		copy(cp, vs)
		tmp.configValues[k] = cp
	}
	for k, v := range s.tenants {
		tmp.tenants[k] = v
	}
	for k, v := range s.schemaVersions {
		tmp.schemaVersions[k] = v
	}
	for k, fs := range s.schemaFields {
		cp := make([]domain.SchemaField, len(fs))
		copy(cp, fs)
		tmp.schemaFields[k] = cp
	}
	for k, ls := range s.fieldLocks {
		cp := make([]domain.TenantFieldLock, len(ls))
		copy(cp, ls)
		tmp.fieldLocks[k] = cp
	}
	copy(tmp.auditLog, s.auditLog)
	return tmp
}

// mergeFrom copies all state from src into s.
// Caller must hold s.mu before calling.
func (s *MemoryStore) mergeFrom(src *MemoryStore) {
	src.mu.Lock()
	defer src.mu.Unlock()
	s.configVersions = src.configVersions
	s.configValues = src.configValues
	s.tenants = src.tenants
	s.schemaVersions = src.schemaVersions
	s.schemaFields = src.schemaFields
	s.fieldLocks = src.fieldLocks
	s.auditLog = src.auditLog
}

// SeedTenantConfig writes a new tenant's default values as config version 1.
func (s *MemoryStore) SeedTenantConfig(ctx context.Context, arg schema.SeedTenantConfigParams) error {
	return s.RunInTx(ctx, func(tx Store) error {
		desc := "Initial config from schema defaults"
		cv, err := tx.CreateConfigVersion(ctx, CreateConfigVersionParams{
			TenantID:    arg.TenantID,
			Version:     1,
			Description: &desc,
			CreatedBy:   arg.Actor,
		})
		if err != nil {
			return err
		}
		for path, v := range arg.Values {
			if err := tx.SetConfigValue(ctx, SetConfigValueParams{
				ConfigVersionID: cv.ID,
				FieldPath:       path,
				Value:           &v.Value,
				Checksum:        &v.Checksum,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

// --- Config versions ---

func (s *MemoryStore) CreateConfigVersion(_ context.Context, arg CreateConfigVersionParams) (domain.ConfigVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	v := domain.ConfigVersion{
		ID:          s.nextID(),
		TenantID:    arg.TenantID,
		Version:     arg.Version,
		Description: arg.Description,
		CreatedBy:   arg.CreatedBy,
		CreatedAt:   time.Now(),
	}
	s.configVersions[v.ID] = v
	return v, nil
}

func (s *MemoryStore) GetConfigVersion(_ context.Context, arg GetConfigVersionParams) (domain.ConfigVersion, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, v := range s.configVersions {
		if v.TenantID == arg.TenantID && v.Version == arg.Version {
			return v, nil
		}
	}
	return domain.ConfigVersion{}, domain.ErrNotFound
}

func (s *MemoryStore) GetLatestConfigVersion(_ context.Context, tenantID string) (domain.ConfigVersion, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var latest domain.ConfigVersion
	found := false
	for _, v := range s.configVersions {
		if v.TenantID == tenantID && (!found || v.Version > latest.Version) {
			latest = v
			found = true
		}
	}
	if !found {
		return domain.ConfigVersion{}, domain.ErrNotFound
	}
	return latest, nil
}

func (s *MemoryStore) ListConfigVersions(_ context.Context, arg ListConfigVersionsParams) ([]domain.ConfigVersion, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []domain.ConfigVersion
	for _, v := range s.configVersions {
		if v.TenantID == arg.TenantID {
			result = append(result, v)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Version > result[j].Version })

	// Pagination.
	if int(arg.Offset) < len(result) {
		result = result[arg.Offset:]
	} else {
		result = nil
	}
	if arg.Limit > 0 && int(arg.Limit) < len(result) {
		result = result[:arg.Limit]
	}
	return result, nil
}

// --- Config values ---

func (s *MemoryStore) SetConfigValue(_ context.Context, arg SetConfigValueParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.configValues[arg.ConfigVersionID] = append(s.configValues[arg.ConfigVersionID], domain.ConfigValue{
		ConfigVersionID: arg.ConfigVersionID,
		FieldPath:       arg.FieldPath,
		Value:           arg.Value,
		Checksum:        arg.Checksum,
		Description:     arg.Description,
	})
	return nil
}

func (s *MemoryStore) GetConfigValues(_ context.Context, configVersionID string) ([]domain.ConfigValue, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.configValues[configVersionID], nil
}

func (s *MemoryStore) GetConfigValueAtVersion(_ context.Context, arg GetConfigValueAtVersionParams) (GetConfigValueAtVersionRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Find the latest version <= arg.Version for this tenant+field.
	var bestVersion int32
	var bestValue *domain.ConfigValue
	for _, cv := range s.configVersions {
		if cv.TenantID == arg.TenantID && cv.Version <= arg.Version {
			for i, val := range s.configValues[cv.ID] {
				if val.FieldPath == arg.FieldPath && cv.Version > bestVersion {
					bestVersion = cv.Version
					bestValue = &s.configValues[cv.ID][i]
				}
			}
		}
	}
	if bestValue == nil {
		return GetConfigValueAtVersionRow{}, domain.ErrNotFound
	}
	return GetConfigValueAtVersionRow{
		FieldPath:   bestValue.FieldPath,
		Value:       bestValue.Value,
		Checksum:    bestValue.Checksum,
		Description: bestValue.Description,
	}, nil
}

func (s *MemoryStore) GetFullConfigAtVersion(_ context.Context, arg GetFullConfigAtVersionParams) ([]GetFullConfigAtVersionRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Collect latest value for each field path up to the given version.
	latest := make(map[string]GetFullConfigAtVersionRow)
	latestVer := make(map[string]int32)

	for _, cv := range s.configVersions {
		if cv.TenantID == arg.TenantID && cv.Version <= arg.Version {
			for _, val := range s.configValues[cv.ID] {
				if cv.Version > latestVer[val.FieldPath] {
					latestVer[val.FieldPath] = cv.Version
					latest[val.FieldPath] = GetFullConfigAtVersionRow{
						FieldPath:   val.FieldPath,
						Value:       val.Value,
						Checksum:    val.Checksum,
						Description: val.Description,
					}
				}
			}
		}
	}

	result := make([]GetFullConfigAtVersionRow, 0, len(latest))
	for _, row := range latest {
		result = append(result, row)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].FieldPath < result[j].FieldPath })
	return result, nil
}

func (s *MemoryStore) GetConfigValuesSince(_ context.Context, arg GetConfigValuesSinceParams) ([]ConfigValueSince, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type versionedValue struct {
		version   int32
		value     *string
		createdBy string
		changedAt time.Time
		fieldPath string
	}
	var deltas []versionedValue
	for _, cv := range s.configVersions {
		if cv.TenantID == arg.TenantID && cv.Version >= arg.StartVersion {
			for _, val := range s.configValues[cv.ID] {
				deltas = append(deltas, versionedValue{
					version:   cv.Version,
					value:     val.Value,
					createdBy: cv.CreatedBy,
					changedAt: cv.CreatedAt,
					fieldPath: val.FieldPath,
				})
			}
		}
	}
	sort.Slice(deltas, func(i, j int) bool {
		if deltas[i].version != deltas[j].version {
			return deltas[i].version < deltas[j].version
		}
		return deltas[i].fieldPath < deltas[j].fieldPath
	})
	result := make([]ConfigValueSince, len(deltas))
	for i, d := range deltas {
		result[i] = ConfigValueSince{
			FieldPath: d.fieldPath,
			Value:     d.value,
			Version:   d.version,
			CreatedBy: d.createdBy,
			ChangedAt: d.changedAt,
		}
	}
	return result, nil
}

// --- Tenant/schema lookups (for validation) ---

func (s *MemoryStore) GetTenantByID(ctx context.Context, id string) (domain.Tenant, error) {
	if s.schemaStore != nil {
		return s.schemaStore.GetTenantByID(ctx, id)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	t, ok := s.tenants[id]
	if !ok {
		return domain.Tenant{}, domain.ErrNotFound
	}
	return t, nil
}

func (s *MemoryStore) GetTenantByName(ctx context.Context, name string) (domain.Tenant, error) {
	if s.schemaStore != nil {
		return s.schemaStore.GetTenantByName(ctx, name)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, t := range s.tenants {
		if t.Name == name {
			return t, nil
		}
	}
	return domain.Tenant{}, domain.ErrNotFound
}

// SetTenant is a test helper to seed tenant data.
func (s *MemoryStore) SetTenant(t domain.Tenant) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tenants[t.ID] = t
}

func (s *MemoryStore) GetSchemaFields(ctx context.Context, schemaVersionID string) ([]domain.SchemaField, error) {
	if s.schemaStore != nil {
		return s.schemaStore.GetSchemaFields(ctx, schemaVersionID)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	fields := s.schemaFields[schemaVersionID]
	if fields == nil {
		return []domain.SchemaField{}, nil
	}
	return fields, nil
}

// SetSchemaFields is a test helper to seed schema field data.
func (s *MemoryStore) SetSchemaFields(schemaVersionID string, fields []domain.SchemaField) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.schemaFields[schemaVersionID] = fields
}

func (s *MemoryStore) GetSchemaVersion(ctx context.Context, arg domain.SchemaVersionKey) (domain.SchemaVersion, error) {
	if s.schemaStore != nil {
		return s.schemaStore.GetSchemaVersion(ctx, schema.GetSchemaVersionParams{SchemaID: arg.SchemaID, Version: arg.Version})
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	key := fmt.Sprintf("%s:%d", arg.SchemaID, arg.Version)
	sv, ok := s.schemaVersions[key]
	if !ok {
		return domain.SchemaVersion{}, domain.ErrNotFound
	}
	return sv, nil
}

// SetSchemaVersion is a test helper to seed schema version data.
func (s *MemoryStore) SetSchemaVersion(sv domain.SchemaVersion) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := fmt.Sprintf("%s:%d", sv.SchemaID, sv.Version)
	s.schemaVersions[key] = sv
}

// --- Field locks ---

func (s *MemoryStore) GetFieldLocks(ctx context.Context, tenantID string) ([]domain.TenantFieldLock, error) {
	if s.schemaStore != nil {
		return s.schemaStore.GetFieldLocks(ctx, tenantID)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.fieldLocks[tenantID], nil
}

// --- Audit ---

func (s *MemoryStore) InsertAuditWriteLog(_ context.Context, arg InsertAuditWriteLogParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.auditLog = append(s.auditLog, auditEntry{params: arg, createdAt: time.Now()})
	return nil
}

func (s *MemoryStore) BulkSetConfigValues(ctx context.Context, args []SetConfigValueParams) error {
	for _, a := range args {
		if err := s.SetConfigValue(ctx, a); err != nil {
			return err
		}
	}
	return nil
}

func (s *MemoryStore) BulkInsertAuditWriteLog(ctx context.Context, args []InsertAuditWriteLogParams) error {
	for _, a := range args {
		if err := s.InsertAuditWriteLog(ctx, a); err != nil {
			return err
		}
	}
	return nil
}
