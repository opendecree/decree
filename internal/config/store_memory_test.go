package config

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/opendecree/decree/internal/audit"
	"github.com/opendecree/decree/internal/schema"
	"github.com/opendecree/decree/internal/storage/domain"
)

func TestMemoryStore_ConfigVersionCRUD(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	v1, err := s.CreateConfigVersion(ctx, CreateConfigVersionParams{
		TenantID: "t1", Version: 1, CreatedBy: "admin",
	})
	require.NoError(t, err)
	assert.Equal(t, int32(1), v1.Version)

	v2, err := s.CreateConfigVersion(ctx, CreateConfigVersionParams{
		TenantID: "t1", Version: 2, CreatedBy: "admin",
	})
	require.NoError(t, err)

	got, err := s.GetConfigVersion(ctx, GetConfigVersionParams{TenantID: "t1", Version: 1})
	require.NoError(t, err)
	assert.Equal(t, v1.ID, got.ID)

	latest, err := s.GetLatestConfigVersion(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, v2.ID, latest.ID)

	_, err = s.GetLatestConfigVersion(ctx, "missing")
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestMemoryStore_ListConfigVersions(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	for i := int32(1); i <= 5; i++ {
		_, err := s.CreateConfigVersion(ctx, CreateConfigVersionParams{
			TenantID: "t1", Version: i, CreatedBy: "admin",
		})
		require.NoError(t, err)
	}

	all, err := s.ListConfigVersions(ctx, ListConfigVersionsParams{TenantID: "t1", Limit: 10})
	require.NoError(t, err)
	assert.Len(t, all, 5)
	assert.Equal(t, int32(5), all[0].Version) // DESC order

	page, err := s.ListConfigVersions(ctx, ListConfigVersionsParams{TenantID: "t1", Limit: 2, Offset: 1})
	require.NoError(t, err)
	assert.Len(t, page, 2)
	assert.Equal(t, int32(4), page[0].Version)
}

func TestMemoryStore_SetAndGetConfigValues(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	v, _ := s.CreateConfigVersion(ctx, CreateConfigVersionParams{
		TenantID: "t1", Version: 1, CreatedBy: "admin",
	})

	val := "hello"
	chk := "abc"
	require.NoError(t, s.SetConfigValue(ctx, SetConfigValueParams{
		ConfigVersionID: v.ID, FieldPath: "app.name", Value: &val, Checksum: &chk,
	}))

	values, err := s.GetConfigValues(ctx, v.ID)
	require.NoError(t, err)
	assert.Len(t, values, 1)
	assert.Equal(t, "app.name", values[0].FieldPath)
}

func TestMemoryStore_GetConfigValueAtVersion(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	v1, _ := s.CreateConfigVersion(ctx, CreateConfigVersionParams{TenantID: "t1", Version: 1, CreatedBy: "a"})
	v2, _ := s.CreateConfigVersion(ctx, CreateConfigVersionParams{TenantID: "t1", Version: 2, CreatedBy: "a"})

	val1 := "old"
	val2 := "new"
	_ = s.SetConfigValue(ctx, SetConfigValueParams{ConfigVersionID: v1.ID, FieldPath: "x", Value: &val1})
	_ = s.SetConfigValue(ctx, SetConfigValueParams{ConfigVersionID: v2.ID, FieldPath: "x", Value: &val2})

	// At version 1, should get "old".
	row, err := s.GetConfigValueAtVersion(ctx, GetConfigValueAtVersionParams{TenantID: "t1", FieldPath: "x", Version: 1})
	require.NoError(t, err)
	assert.Equal(t, "old", *row.Value)

	// At version 2, should get "new".
	row, err = s.GetConfigValueAtVersion(ctx, GetConfigValueAtVersionParams{TenantID: "t1", FieldPath: "x", Version: 2})
	require.NoError(t, err)
	assert.Equal(t, "new", *row.Value)

	// Missing field.
	_, err = s.GetConfigValueAtVersion(ctx, GetConfigValueAtVersionParams{TenantID: "t1", FieldPath: "missing", Version: 2})
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestMemoryStore_GetFullConfigAtVersion(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	v1, _ := s.CreateConfigVersion(ctx, CreateConfigVersionParams{TenantID: "t1", Version: 1, CreatedBy: "a"})
	v2, _ := s.CreateConfigVersion(ctx, CreateConfigVersionParams{TenantID: "t1", Version: 2, CreatedBy: "a"})

	a := "1"
	b := "2"
	bNew := "3"
	_ = s.SetConfigValue(ctx, SetConfigValueParams{ConfigVersionID: v1.ID, FieldPath: "a", Value: &a})
	_ = s.SetConfigValue(ctx, SetConfigValueParams{ConfigVersionID: v1.ID, FieldPath: "b", Value: &b})
	_ = s.SetConfigValue(ctx, SetConfigValueParams{ConfigVersionID: v2.ID, FieldPath: "b", Value: &bNew})

	rows, err := s.GetFullConfigAtVersion(ctx, GetFullConfigAtVersionParams{TenantID: "t1", Version: 2})
	require.NoError(t, err)
	assert.Len(t, rows, 2)
	assert.Equal(t, "a", rows[0].FieldPath)
	assert.Equal(t, "1", *rows[0].Value)
	assert.Equal(t, "b", rows[1].FieldPath)
	assert.Equal(t, "3", *rows[1].Value) // Updated in v2
}

func TestMemoryStore_TenantLookup(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	_, err := s.GetTenantByID(ctx, "missing")
	assert.ErrorIs(t, err, domain.ErrNotFound)

	s.SetTenant(domain.Tenant{ID: "t1", Name: "acme"})
	got, err := s.GetTenantByID(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, "acme", got.Name)

	got, err = s.GetTenantByName(ctx, "acme")
	require.NoError(t, err)
	assert.Equal(t, "t1", got.ID)

	_, err = s.GetTenantByName(ctx, "missing")
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestMemoryStore_SchemaLookup(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	s.SetSchemaVersion(domain.SchemaVersion{ID: "sv1", SchemaID: "s1", Version: 1})
	s.SetSchemaFields("sv1", []domain.SchemaField{{Path: "x", FieldType: "string"}})

	sv, err := s.GetSchemaVersion(ctx, domain.SchemaVersionKey{SchemaID: "s1", Version: 1})
	require.NoError(t, err)
	assert.Equal(t, "sv1", sv.ID)

	fields, err := s.GetSchemaFields(ctx, "sv1")
	require.NoError(t, err)
	assert.Len(t, fields, 1)

	_, err = s.GetSchemaVersion(ctx, domain.SchemaVersionKey{SchemaID: "s1", Version: 99})
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestMemoryStore_FieldLocks(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	locks, err := s.GetFieldLocks(ctx, "t1")
	require.NoError(t, err)
	assert.Empty(t, locks)
}

func TestMemoryStore_AuditLog(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	require.NoError(t, s.InsertAuditWriteLog(ctx, InsertAuditWriteLogParams{
		TenantID: "t1", Actor: "admin", Action: "set_field",
	}))
	assert.Len(t, s.auditLog, 1)
}

func TestMemoryStore_GetConfigValuesSince(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	v1, _ := s.CreateConfigVersion(ctx, CreateConfigVersionParams{TenantID: "t1", Version: 1, CreatedBy: "alice"})
	v2, _ := s.CreateConfigVersion(ctx, CreateConfigVersionParams{TenantID: "t1", Version: 2, CreatedBy: "bob"})
	v3, _ := s.CreateConfigVersion(ctx, CreateConfigVersionParams{TenantID: "t1", Version: 3, CreatedBy: "carol"})

	val1 := "v1"
	val2 := "v2"
	val3 := "v3"
	_ = s.SetConfigValue(ctx, SetConfigValueParams{ConfigVersionID: v1.ID, FieldPath: "x", Value: &val1})
	_ = s.SetConfigValue(ctx, SetConfigValueParams{ConfigVersionID: v2.ID, FieldPath: "x", Value: &val2})
	_ = s.SetConfigValue(ctx, SetConfigValueParams{ConfigVersionID: v3.ID, FieldPath: "x", Value: &val3})

	// StartVersion=2 should return versions 2 and 3 only.
	rows, err := s.GetConfigValuesSince(ctx, GetConfigValuesSinceParams{TenantID: "t1", StartVersion: 2})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, int32(2), rows[0].Version)
	assert.Equal(t, "v2", *rows[0].Value)
	assert.Equal(t, "bob", rows[0].CreatedBy)
	assert.Equal(t, int32(3), rows[1].Version)
	assert.Equal(t, "v3", *rows[1].Value)

	// StartVersion=1 returns all three.
	all, err := s.GetConfigValuesSince(ctx, GetConfigValuesSinceParams{TenantID: "t1", StartVersion: 1})
	require.NoError(t, err)
	assert.Len(t, all, 3)

	// Different tenant returns nothing.
	other, err := s.GetConfigValuesSince(ctx, GetConfigValuesSinceParams{TenantID: "t2", StartVersion: 1})
	require.NoError(t, err)
	assert.Empty(t, other)
}

func TestMemoryStore_RunInTx(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	err := s.RunInTx(ctx, func(tx Store) error {
		_, err := tx.CreateConfigVersion(ctx, CreateConfigVersionParams{
			TenantID: "t1", Version: 1, CreatedBy: "admin",
		})
		return err
	})
	require.NoError(t, err)

	v, err := s.GetLatestConfigVersion(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, int32(1), v.Version)
}

func TestMemoryStore_RunInTx_Rollback(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	sentinel := errors.New("force rollback")
	err := s.RunInTx(ctx, func(tx Store) error {
		_, _ = tx.CreateConfigVersion(ctx, CreateConfigVersionParams{
			TenantID: "t1", Version: 1, CreatedBy: "admin",
		})
		return sentinel
	})
	require.ErrorIs(t, err, sentinel)

	// Version must not be visible after rollback.
	_, err = s.GetLatestConfigVersion(ctx, "t1")
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestMemoryStore_BulkSetConfigValues(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	v, err := s.CreateConfigVersion(ctx, CreateConfigVersionParams{
		TenantID: "t1", Version: 1, CreatedBy: "admin",
	})
	require.NoError(t, err)

	valA := "hello"
	chkA := "chk-a"
	valB := "42"

	err = s.BulkSetConfigValues(ctx, []SetConfigValueParams{
		{
			ConfigVersionID: v.ID,
			FieldPath:       "app.name",
			Value:           &valA,
			Checksum:        &chkA,
		},
		{
			ConfigVersionID: v.ID,
			FieldPath:       "app.retries",
			Value:           &valB,
		},
	})
	require.NoError(t, err)

	values, err := s.GetConfigValues(ctx, v.ID)
	require.NoError(t, err)
	require.Len(t, values, 2)

	assert.Equal(t, "app.name", values[0].FieldPath)
	require.NotNil(t, values[0].Value)
	assert.Equal(t, "hello", *values[0].Value)
	require.NotNil(t, values[0].Checksum)
	assert.Equal(t, "chk-a", *values[0].Checksum)

	assert.Equal(t, "app.retries", values[1].FieldPath)
	require.NotNil(t, values[1].Value)
	assert.Equal(t, "42", *values[1].Value)
	assert.Nil(t, values[1].Checksum)

	// Empty bulk call should be a no-op.
	err = s.BulkSetConfigValues(ctx, nil)
	require.NoError(t, err)

	valuesAfterNoop, err := s.GetConfigValues(ctx, v.ID)
	require.NoError(t, err)
	assert.Len(t, valuesAfterNoop, 2)
}

func TestMemoryStore_RunInTx_ClonesAllFields(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	// Pre-populate every map field so all for-loop bodies in clone() execute.

	// configVersions
	cv, err := s.CreateConfigVersion(ctx, CreateConfigVersionParams{
		TenantID: "t1", Version: 1, CreatedBy: "admin",
	})
	require.NoError(t, err)

	// configValues
	val := "hello"
	require.NoError(t, s.SetConfigValue(ctx, SetConfigValueParams{
		ConfigVersionID: cv.ID, FieldPath: "app.name", Value: &val,
	}))

	// tenants
	s.SetTenant(domain.Tenant{ID: "t1", Name: "acme"})

	// schemaVersions
	s.SetSchemaVersion(domain.SchemaVersion{ID: "sv1", SchemaID: "s1", Version: 1})

	// schemaFields
	s.SetSchemaFields("sv1", []domain.SchemaField{{Path: "x", FieldType: "string"}})

	// fieldLocks (written directly since GetFieldLocks has no setter — use auditLog via Insert)
	s.mu.Lock()
	s.fieldLocks["t1"] = []domain.TenantFieldLock{{TenantID: "t1", FieldPath: "db.host"}}
	s.mu.Unlock()

	// auditLog
	require.NoError(t, s.InsertAuditWriteLog(ctx, InsertAuditWriteLogParams{
		TenantID: "t1", Actor: "admin", Action: "set_field",
	}))

	// RunInTx should clone all non-empty maps and commit.
	err = s.RunInTx(ctx, func(tx Store) error {
		_, err := tx.CreateConfigVersion(ctx, CreateConfigVersionParams{
			TenantID: "t1", Version: 2, CreatedBy: "admin",
		})
		return err
	})
	require.NoError(t, err)

	// Version 2 must be committed.
	v, err := s.GetLatestConfigVersion(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, int32(2), v.Version)
}

func TestMemoryStore_BulkInsertAuditWriteLog(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()

	newValue1 := `"on"`
	newValue2 := `"off"`
	version := int32(3)

	err := s.BulkInsertAuditWriteLog(ctx, []InsertAuditWriteLogParams{
		{
			TenantID:      "t1",
			Actor:         "alice",
			Action:        "set_field",
			ObjectKind:    "field",
			FieldPath:     strPtr("flags.feature_x"),
			NewValue:      &newValue1,
			ConfigVersion: &version,
			Metadata:      []byte(`{"source":"test"}`),
		},
		{
			TenantID:      "t1",
			Actor:         "bob",
			Action:        "set_field",
			ObjectKind:    "field",
			FieldPath:     strPtr("flags.feature_y"),
			NewValue:      &newValue2,
			ConfigVersion: &version,
		},
	})
	require.NoError(t, err)
	require.Len(t, s.auditLog, 2)

	assert.Equal(t, "alice", s.auditLog[0].params.Actor)
	assert.Equal(t, "set_field", s.auditLog[0].params.Action)
	require.NotNil(t, s.auditLog[0].params.FieldPath)
	assert.Equal(t, "flags.feature_x", *s.auditLog[0].params.FieldPath)
	assert.False(t, s.auditLog[0].createdAt.IsZero())

	assert.Equal(t, "bob", s.auditLog[1].params.Actor)
	require.NotNil(t, s.auditLog[1].params.FieldPath)
	assert.Equal(t, "flags.feature_y", *s.auditLog[1].params.FieldPath)
	assert.False(t, s.auditLog[1].createdAt.IsZero())

	// Empty bulk call should be a no-op.
	err = s.BulkInsertAuditWriteLog(ctx, nil)
	require.NoError(t, err)
	assert.Len(t, s.auditLog, 2)
}

func TestMemoryStore_WithMemorySchemaStore(t *testing.T) {
	ctx := context.Background()
	schemas := schema.NewMemoryStore()
	sc, err := schemas.CreateSchema(ctx, schema.CreateSchemaParams{Name: "app"})
	require.NoError(t, err)
	sv, err := schemas.CreateSchemaVersion(ctx, schema.CreateSchemaVersionParams{SchemaID: sc.ID, Version: 1})
	require.NoError(t, err)
	field, err := schemas.CreateSchemaField(ctx, schema.CreateSchemaFieldParams{
		SchemaVersionID: sv.ID, Path: "app.name", FieldType: domain.FieldTypeString,
	})
	require.NoError(t, err)
	tenant, err := schemas.CreateTenant(ctx, schema.CreateTenantParams{Name: "acme", SchemaID: sc.ID, SchemaVersion: 1})
	require.NoError(t, err)
	require.NoError(t, schemas.CreateFieldLock(ctx, schema.CreateFieldLockParams{TenantID: tenant.ID, FieldPath: "app.name"}))

	s := NewMemoryStore(WithMemorySchemaStore(schemas))
	check := func(s Store) {
		byID, err := s.GetTenantByID(ctx, tenant.ID)
		require.NoError(t, err)
		assert.Equal(t, tenant, byID)

		byName, err := s.GetTenantByName(ctx, "acme")
		require.NoError(t, err)
		assert.Equal(t, tenant, byName)

		version, err := s.GetSchemaVersion(ctx, domain.SchemaVersionKey{SchemaID: sc.ID, Version: 1})
		require.NoError(t, err)
		assert.Equal(t, sv.ID, version.ID)

		fields, err := s.GetSchemaFields(ctx, sv.ID)
		require.NoError(t, err)
		assert.Equal(t, []domain.SchemaField{field}, fields)

		locks, err := s.GetFieldLocks(ctx, tenant.ID)
		require.NoError(t, err)
		require.Len(t, locks, 1)
		assert.Equal(t, "app.name", locks[0].FieldPath)

		_, err = s.GetTenantByID(ctx, "missing")
		assert.ErrorIs(t, err, domain.ErrNotFound)
	}

	check(s)
	require.NoError(t, s.RunInTx(ctx, func(tx Store) error {
		check(tx)
		return nil
	}))
}

func TestMemoryStore_WithMemoryAuditStore(t *testing.T) {
	ctx := context.Background()
	auditStore := audit.NewMemoryStore()
	s := NewMemoryStore(WithMemoryAuditStore(auditStore))
	path, value, version := "app.name", "decree", int32(3)
	entry := InsertAuditWriteLogParams{
		TenantID: "t1", Actor: "admin", Action: "set_field", ObjectKind: "field",
		FieldPath: &path, NewValue: &value, ConfigVersion: &version,
	}

	// A rolled back transaction must not leave an entry behind.
	errRollback := errors.New("rollback")
	require.ErrorIs(t, s.RunInTx(ctx, func(tx Store) error {
		require.NoError(t, tx.InsertAuditWriteLog(ctx, entry))
		return errRollback
	}), errRollback)
	entries, err := auditStore.GetAuditWriteLogOrdered(ctx, "t1")
	require.NoError(t, err)
	assert.Empty(t, entries)

	// Each entry is sent once, even when more transactions follow.
	for range 2 {
		require.NoError(t, s.RunInTx(ctx, func(tx Store) error {
			return tx.InsertAuditWriteLog(ctx, entry)
		}))
	}
	entries, err = auditStore.GetAuditWriteLogOrdered(ctx, "t1")
	require.NoError(t, err)
	require.Len(t, entries, 2)
	assert.Equal(t, "admin", entries[0].Actor)
	assert.Equal(t, "set_field", entries[0].Action)
	assert.Equal(t, &path, entries[0].FieldPath)
	assert.Equal(t, &value, entries[0].NewValue)
	assert.Equal(t, &version, entries[0].ConfigVersion)
}

func TestMemoryStore_SeedTenantConfig(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	require.NoError(t, s.SeedTenantConfig(ctx, schema.SeedTenantConfigParams{
		TenantID: "t1", Actor: "admin",
		Values: map[string]schema.SeedValue{
			"app.name": {Value: "decree", Checksum: "c1"},
			"app.mode": {Value: "fast", Checksum: "c2"},
		},
	}))

	latest, err := s.GetLatestConfigVersion(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, int32(1), latest.Version)
	assert.Equal(t, "admin", latest.CreatedBy)

	values, err := s.GetConfigValues(ctx, latest.ID)
	require.NoError(t, err)
	got := make(map[string][2]string)
	for _, v := range values {
		got[v.FieldPath] = [2]string{*v.Value, *v.Checksum}
	}
	assert.Equal(t, map[string][2]string{"app.name": {"decree", "c1"}, "app.mode": {"fast", "c2"}}, got)
}
