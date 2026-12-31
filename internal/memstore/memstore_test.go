package memstore

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "github.com/opendecree/decree/api/centralconfig/v1"
	"github.com/opendecree/decree/internal/audit"
	"github.com/opendecree/decree/internal/auth"
	"github.com/opendecree/decree/internal/cache"
	"github.com/opendecree/decree/internal/config"
	"github.com/opendecree/decree/internal/pubsub"
	"github.com/opendecree/decree/internal/schema"
	"github.com/opendecree/decree/internal/validation"
)

type services struct {
	stores *Stores
	schema *schema.Service
	config *config.Service
	audit  *audit.Service
}

func newServices(t *testing.T) services {
	t.Helper()
	mem := New()
	validators := validation.NewValidatorFactory(mem.ValidationStore())
	configCache := cache.NewMemoryCache(context.Background(), 0)
	t.Cleanup(configCache.Stop)
	ps := pubsub.NewMemoryPubSub()
	t.Cleanup(func() { _ = ps.Close() })
	return services{
		stores: mem,
		schema: schema.NewService(mem.Schema, schema.WithValidators(validators)),
		config: config.NewService(mem.Config, configCache, ps, ps, config.WithValidators(validators)),
		audit:  audit.NewService(mem.Audit, slog.Default(), nil),
	}
}

func as(role auth.Role, tenantIDs ...string) context.Context {
	claims := &auth.Claims{Role: role, TenantIDs: tenantIDs}
	claims.Subject = "tester"
	return auth.ContextWithClaims(context.Background(), claims)
}

// newTenant creates the tenant "acme" on a published schema and returns its ID.
func (s services) newTenant(t *testing.T, fields ...*pb.SchemaField) string {
	t.Helper()
	ctx := as(auth.RoleSuperAdmin)
	sr, err := s.schema.CreateSchema(ctx, &pb.CreateSchemaRequest{Name: "acme", Fields: fields})
	require.NoError(t, err)
	_, err = s.schema.PublishSchema(ctx, &pb.PublishSchemaRequest{Id: sr.Schema.Id, Version: 1})
	require.NoError(t, err)
	tr, err := s.schema.CreateTenant(ctx, &pb.CreateTenantRequest{Name: "acme", SchemaId: sr.Schema.Id, SchemaVersion: 1})
	require.NoError(t, err)
	return tr.Tenant.Id
}

func stringField(path string) *pb.SchemaField {
	return &pb.SchemaField{Path: path, Type: pb.FieldType_FIELD_TYPE_STRING}
}

func stringValue(v string) *pb.TypedValue {
	return &pb.TypedValue{Kind: &pb.TypedValue_StringValue{StringValue: v}}
}

func (s services) values(t *testing.T, tenant string) map[string]string {
	t.Helper()
	resp, err := s.config.GetConfig(as(auth.RoleSuperAdmin), &pb.GetConfigRequest{TenantId: tenant})
	require.NoError(t, err)
	out := make(map[string]string)
	for _, v := range resp.Config.Values {
		out[v.FieldPath] = v.Value.GetStringValue()
	}
	return out
}

func TestConfigSeesTenantAndSchema(t *testing.T) {
	s := newServices(t)
	ctx := as(auth.RoleSuperAdmin)
	secret := stringField("app.secret")
	secret.Sensitive = true
	id := s.newTenant(t, stringField("app.name"), secret)

	for path, value := range map[string]string{"app.name": "decree", "app.secret": "s3cr3t"} {
		// By name, which is resolved through the tenant lookup too.
		_, err := s.config.SetField(ctx, &pb.SetFieldRequest{TenantId: "acme", FieldPath: path, Value: stringValue(value)})
		require.NoError(t, err)
	}

	assert.Equal(t, map[string]string{"app.name": "decree", "app.secret": "[REDACTED]"}, s.values(t, id))
}

func TestConfigEnforcesFieldLocks(t *testing.T) {
	s := newServices(t)
	id := s.newTenant(t, stringField("app.name"))
	admin := as(auth.RoleAdmin, id)
	set := func() error {
		_, err := s.config.SetField(admin, &pb.SetFieldRequest{TenantId: id, FieldPath: "app.name", Value: stringValue("x")})
		return err
	}

	_, err := s.schema.LockField(as(auth.RoleSuperAdmin), &pb.LockFieldRequest{TenantId: id, FieldPath: "app.name"})
	require.NoError(t, err)
	err = set()
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	assert.ErrorContains(t, err, "locked")

	_, err = s.schema.UnlockField(as(auth.RoleSuperAdmin), &pb.UnlockFieldRequest{TenantId: id, FieldPath: "app.name"})
	require.NoError(t, err)
	assert.NoError(t, set())
}

func TestNewTenantGetsSchemaDefaults(t *testing.T) {
	s := newServices(t)
	field := stringField("app.name")
	def := "from-schema"
	field.DefaultValue = &def
	id := s.newTenant(t, field)

	assert.Equal(t, map[string]string{"app.name": "from-schema"}, s.values(t, id))

	resp, err := s.config.SetField(as(auth.RoleSuperAdmin), &pb.SetFieldRequest{TenantId: id, FieldPath: "app.name", Value: stringValue("changed")})
	require.NoError(t, err)
	assert.Equal(t, int32(2), resp.ConfigVersion.Version, "the defaults are version 1")
}

func TestAuditLogHasEntriesFromAllServices(t *testing.T) {
	s := newServices(t)
	ctx := as(auth.RoleSuperAdmin)
	id := s.newTenant(t, stringField("app.name"))
	_, err := s.config.SetField(ctx, &pb.SetFieldRequest{TenantId: id, FieldPath: "app.name", Value: stringValue("x")})
	require.NoError(t, err)
	_, err = s.schema.LockField(ctx, &pb.LockFieldRequest{TenantId: id, FieldPath: "app.name"})
	require.NoError(t, err)

	// A rejected write must not leave an entry behind.
	_, err = s.config.SetField(ctx, &pb.SetFieldRequest{TenantId: id, FieldPath: "no.such.field", Value: stringValue("x")})
	require.Error(t, err)

	resp, err := s.audit.QueryWriteLog(ctx, &pb.QueryWriteLogRequest{})
	require.NoError(t, err)
	kinds := make(map[string]int)
	for _, e := range resp.Entries {
		kinds[e.ObjectKind]++
		assert.Equal(t, "tester", e.Actor)
	}
	assert.Equal(t, map[string]int{"schema": 2, "tenant": 1, "field": 1, "lock": 1}, kinds)

	chain, err := s.audit.VerifyChain(ctx, &pb.VerifyChainRequest{TenantId: id})
	require.NoError(t, err)
	assert.True(t, chain.Ok)
}

func TestUnusedFieldsComeFromTenantSchema(t *testing.T) {
	s := newServices(t)
	ctx := as(auth.RoleSuperAdmin)
	id := s.newTenant(t, stringField("app.name"), stringField("app.color"))
	unused := func(tenantID string) []string {
		resp, err := s.audit.GetUnusedFields(ctx, &pb.GetUnusedFieldsRequest{
			TenantId: tenantID, Since: timestamppb.New(time.Now().Add(-time.Hour)),
		})
		require.NoError(t, err)
		return resp.FieldPaths
	}

	assert.Equal(t, []string{"app.color", "app.name"}, unused(id))

	now := time.Now()
	require.NoError(t, s.stores.Audit.UpsertUsageStats(ctx, audit.UpsertUsageStatsParams{
		TenantID: id, FieldPath: "app.name", PeriodStart: now.Truncate(time.Hour), ReadCount: 1, LastReadAt: now,
	}))
	assert.Equal(t, []string{"app.color"}, unused(id))

	assert.Empty(t, unused("11111111-1111-4111-8111-111111111111"), "unknown tenant")
}

// Concurrent transactions must not overwrite each other's changes.
func TestConcurrentWritesAreKept(t *testing.T) {
	s := newServices(t)
	ctx := as(auth.RoleSuperAdmin)
	sr, err := s.schema.CreateSchema(ctx, &pb.CreateSchemaRequest{Name: "shared", Fields: []*pb.SchemaField{stringField("app.name")}})
	require.NoError(t, err)
	_, err = s.schema.PublishSchema(ctx, &pb.PublishSchemaRequest{Id: sr.Schema.Id, Version: 1})
	require.NoError(t, err)

	const n = 50
	ids := make([]string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			tr, err := s.schema.CreateTenant(ctx, &pb.CreateTenantRequest{
				Name: fmt.Sprintf("tenant-%d", i), SchemaId: sr.Schema.Id, SchemaVersion: 1,
			})
			if !assert.NoError(t, err) {
				return
			}
			ids[i] = tr.Tenant.Id
			_, err = s.config.SetField(ctx, &pb.SetFieldRequest{
				TenantId: ids[i], FieldPath: "app.name", Value: stringValue(ids[i]),
			})
			assert.NoError(t, err)
		})
	}
	wg.Wait()
	for _, id := range ids {
		assert.Equal(t, id, s.values(t, id)["app.name"])
	}
}
