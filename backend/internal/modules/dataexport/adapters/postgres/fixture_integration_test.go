//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/adapters/postgres"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/db"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/dbtest"
)

var now = time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC)

// fixture is the database with the module's repositories; queued are the
// exports whose job was queued.
type fixture struct {
	db      *db.DB
	exports *postgres.ExportRepository
	chunks  *postgres.ChunkStore
	source  *postgres.Source
	queued  []uuid.UUID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{db: dbtest.New(t)}
	f.exports = postgres.NewExportRepository(f.db, func(_ context.Context, _ pgx.Tx, _, exportID uuid.UUID) error {
		f.queued = append(f.queued, exportID)
		return nil
	})
	f.chunks = postgres.NewChunkStore(f.db)
	f.source = postgres.NewSource(f.db)
	return f
}

// seed stores a tenant and its owner directly: the module does not depend
// on identity, but its tables reference both.
func (f *fixture) seed(t *testing.T, name, template string) (tenant, user uuid.UUID) {
	t.Helper()
	tenant, user = uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	f.exec(t, tenant,
		"INSERT INTO tenants (id, name, nit, status, business_template, created_at) VALUES ($1, $2, '900123456-8', 'active', $3, $4)",
		tenant, name, template, now)
	f.exec(t, tenant,
		"INSERT INTO users (id, tenant_id, email, name, password_hash, role, active, created_at) VALUES ($1, $2, 'dueno@negocio.co', 'Ana', '$argon2id$secreto', 'owner', true, $3)",
		user, tenant, now)
	return tenant, user
}

// exec runs sql within tenant.
func (f *fixture) exec(t *testing.T, tenant uuid.UUID, sql string, args ...any) {
	t.Helper()
	require.NoError(t, f.db.WithTenantTx(t.Context(), tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), sql, args...)
		return err
	}))
}

// pending stores a new pending export of the tenant.
func (f *fixture) pending(t *testing.T, tenant, user uuid.UUID) *domain.Export {
	t.Helper()
	e, err := domain.NewExport(tenant, user, now)
	require.NoError(t, err)
	require.NoError(t, f.exports.Create(t.Context(), e))
	return e
}
