//go:build e2e

package e2e

// JWT auth e2e suite — decree#470.
//
// Requires:
//
//	SERVICE_JWT_ADDR=localhost:9091   (service-jwt in docker-compose.yml)
//	JWKS_SERVER_ADDR=localhost:8090  (jwks-server in docker-compose.yml, optional)
//
// All tests are skipped when SERVICE_JWT_ADDR is unset. Run via:
//
//	make e2e-jwt

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/opendecree/decree/sdk/adminclient"
	"github.com/opendecree/decree/sdk/configclient"
	"github.com/opendecree/decree/sdk/grpctransport"
)

// TestJWTRoleActionMatrix mirrors TestRoleActionMatrix but authenticates every
// call via a signed JWT bearer token. The policy table is identical; this test
// verifies the JWT interceptor enforces the same RBAC rules as metadata auth.
func TestJWTRoleActionMatrix(t *testing.T) {
	if jwtServiceAddr() == "" {
		t.Skip("skip: SERVICE_JWT_ADDR not set — run via `make e2e-jwt`")
	}

	issuer := newJWTIssuer(t)
	conn := dialJWTService(t, issuer)
	fx := bootstrapJWTMatrixFixture(t, issuer, conn, "jm1")
	rpcs := allRPCs()

	for _, role := range allRoles {
		role := role
		t.Run(string(role), func(t *testing.T) {
			caller := buildJWTRoleCaller(t, issuer, conn, role, fx.tenantID)
			for _, spec := range rpcs {
				spec := spec
				expectAllow := spec.policy[role]
				t.Run(spec.name, func(t *testing.T) {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					err := spec.invoke(ctx, t, caller, fx)
					if expectAllow {
						assert.False(t, isAuthDenied(err),
							"role=%s rpc=%s expected allow; got: %v",
							role, spec.name, err)
					} else {
						assert.True(t, isAuthDenied(err),
							"role=%s rpc=%s expected auth denial; got: %v",
							role, spec.name, err)
						assert.False(t, isUnauthenticated(err),
							"role=%s rpc=%s: the token itself was not accepted", role, spec.name)
					}
				})
			}
		})
	}
}

// TestJWTTenantAccessMatrix mirrors TestTenantAccessMatrix: for every write RPC,
// verifies that an in-scope JWT caller is allowed and an out-of-scope JWT caller
// is denied, irrespective of the role expressed in the token.
func TestJWTTenantAccessMatrix(t *testing.T) {
	if jwtServiceAddr() == "" {
		t.Skip("skip: SERVICE_JWT_ADDR not set — run via `make e2e-jwt`")
	}

	issuer := newJWTIssuer(t)
	conn := dialJWTService(t, issuer)
	rpcs := writeRPCs()

	for _, spec := range rpcs {
		spec := spec
		t.Run(spec.name, func(t *testing.T) {
			t.Run("in_scope_allowed", func(t *testing.T) {
				fx := bootstrapJWTMatrixFixture(t, issuer, conn, "jm2-in")
				caller := jwtScopedClients(t, issuer, conn, roleAdmin, fx.tenantID)

				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				err := spec.invoke(ctx, t, caller, fx.tenantID, fx.schemaID)
				assert.False(t, isAuthDenied(err),
					"in-scope JWT admin must not get auth denial on %s; got: %v", spec.name, err)
			})

			t.Run("out_of_scope_denied", func(t *testing.T) {
				targetFx := bootstrapJWTMatrixFixture(t, issuer, conn, "jm2-out-target")
				otherFx := bootstrapJWTMatrixFixture(t, issuer, conn, "jm2-out-other")

				caller := jwtScopedClients(t, issuer, conn, roleAdmin, otherFx.tenantID)

				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				err := spec.invoke(ctx, t, caller, targetFx.tenantID, targetFx.schemaID)
				assert.True(t, isAuthDenied(err),
					"out-of-scope JWT admin must be denied on %s; got: %v", spec.name, err)
				assert.False(t, isUnauthenticated(err),
					"%s: the token itself was not accepted", spec.name)
			})
		})
	}
}

// TestJWTRotation verifies graceful key rotation:
//
//  1. Mint T1 with the initial key K1 — verify it works.
//  2. Rotate JWKS: K2 becomes the active signing key; K1 stays in JWKS.
//  3. Mint T2 with K2 — verify it works.
//  4. T1 (signed with K1) must still work: K1 is still in JWKS during the
//     grace period.
func TestJWTRotation(t *testing.T) {
	if jwtServiceAddr() == "" {
		t.Skip("skip: SERVICE_JWT_ADDR not set — run via `make e2e-jwt`")
	}

	issuer := newJWTIssuer(t)
	conn := dialJWTService(t, issuer)
	ctx := context.Background()

	// Step 1: mint T1 with K1 and verify it works.
	t1 := issuer.mustSign(t, "superadmin")
	c1 := jwtClientWithToken(t, conn, t1)
	_, err := c1.admin.ListSchemas(ctx)
	require.NoError(t, err, "T1 (K1) must work before rotation")

	// Step 2: rotate — K2 becomes active, K1 remains in JWKS.
	retiredKID, activeKID := issuer.rotate(t)
	t.Logf("rotated: retired=%s active=%s", retiredKID, activeKID)

	// Step 3: mint T2 with K2 and verify it works.
	c2 := jwtScopedClients(t, issuer, conn, roleSuperadmin)
	_, err = c2.admin.ListSchemas(ctx)
	require.NoError(t, err, "T2 (K2) must work after rotation")

	// Step 4: T1 (signed with K1) must still work — K1 is still in JWKS.
	_, err = c1.admin.ListSchemas(ctx)
	require.NoError(t, err, "T1 (K1) must still work while K1 is in JWKS (grace period)")
}

// TestJWTExpiredToken verifies that a token with exp in the past is rejected
// with codes.Unauthenticated before any handler logic runs.
func TestJWTExpiredToken(t *testing.T) {
	if jwtServiceAddr() == "" {
		t.Skip("skip: SERVICE_JWT_ADDR not set — run via `make e2e-jwt`")
	}

	issuer := newJWTIssuer(t)
	conn := dialJWTService(t, issuer)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// The client also reports "unauthenticated" when it refuses to send a token
	// at all, so first check that a valid one gets through on this connection.
	valid := jwtClientWithToken(t, conn, issuer.mustSign(t, "superadmin"))
	_, err := valid.admin.ListSchemas(ctx)
	require.NoError(t, err, "valid token must be accepted")

	expired := jwtClientWithToken(t, conn, issuer.mustSignExpired(t, "superadmin"))
	_, err = expired.admin.ListSchemas(ctx)
	require.ErrorIs(t, err, adminclient.ErrUnauthenticated, "expired token must be rejected")
}

// TestJWTGatewayHTTPS verifies that a server with TLS enabled also starts its
// HTTP gateway, serves it over HTTPS only, and enforces authentication there.
func TestJWTGatewayHTTPS(t *testing.T) {
	if jwtServiceAddr() == "" {
		t.Skip("skip: SERVICE_JWT_ADDR not set — run via `make e2e-jwt`")
	}

	issuer := newJWTIssuer(t)
	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{TLSClientConfig: issuer.clientTLS(t)},
	}
	t.Cleanup(client.CloseIdleConnections)
	get := func(scheme, token string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, scheme+"://"+jwtGatewayAddr()+"/v1/schemas", nil)
		require.NoError(t, err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		return resp.StatusCode
	}

	token := issuer.mustSign(t, "superadmin")
	assert.Equal(t, http.StatusOK, get("https", token))
	assert.Equal(t, http.StatusUnauthorized, get("https", ""))
	assert.Equal(t, http.StatusBadRequest, get("http", ""), "plaintext HTTP must be refused")
}

// TestJWTServerInfo verifies that the service-jwt reports jwt_auth=true.
func TestJWTServerInfo(t *testing.T) {
	if jwtServiceAddr() == "" {
		t.Skip("skip: SERVICE_JWT_ADDR not set — run via `make e2e-jwt`")
	}

	issuer := newJWTIssuer(t)
	conn := dialJWTService(t, issuer)
	sa := jwtScopedClients(t, issuer, conn, roleSuperadmin)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	info, err := sa.admin.GetServerInfo(ctx)
	require.NoError(t, err)
	assert.True(t, info.Features["jwt_auth"], "service-jwt must advertise jwt_auth=true")
}

// jwtClientWithToken builds a minimal clients bundle authenticated by a
// pre-minted token string. Used to verify a specific token still works (or
// fails) without asking the issuer to mint a new one.
func jwtClientWithToken(t *testing.T, conn *grpc.ClientConn, token string) *clients {
	t.Helper()
	opts := []grpctransport.Option{grpctransport.WithBearerToken(token)}
	cfgTransport, err := grpctransport.NewConfigTransport(conn, opts...)
	if err != nil {
		t.Fatalf("NewConfigTransport: %v", err)
	}
	admin, err := grpctransport.NewAdminClient(conn, opts...)
	if err != nil {
		t.Fatalf("NewAdminClient: %v", err)
	}
	return &clients{
		conn:         conn,
		admin:        admin,
		cfg:          configclient.New(cfgTransport),
		cfgTransport: cfgTransport,
		role:         roleSuperadmin,
	}
}
