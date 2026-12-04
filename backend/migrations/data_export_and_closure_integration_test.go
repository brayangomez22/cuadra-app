//go:build integration

package migrations_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/platform/dbtest"
)

// dataExportAndClosureAdded is 00041: the exports and the account closure.
const dataExportAndClosureAdded = 41

// closeTenant marks tenant closing with its grace period ending at purgeAfter.
func closeTenant(t *testing.T, s *dbtest.Server, tenant uuid.UUID, purgeAfter time.Time) {
	t.Helper()
	_, err := connect(t, s.SuperuserURL).Exec(t.Context(), `
		UPDATE tenants SET status = 'closing', closure_requested_at = $2, purge_after = $3,
			closure_requested_by = (SELECT id FROM users WHERE tenant_id = $1 LIMIT 1)
		WHERE id = $1`, tenant, purgeAfter.Add(-30*24*time.Hour), purgeAfter)
	require.NoError(t, err)
}

func purgeClosed(t *testing.T, s *dbtest.Server, tenant uuid.UUID, now time.Time) string {
	t.Helper()
	var result string
	require.NoError(t, connect(t, s.AppURL).QueryRow(t.Context(), "SELECT purge_closed_tenant($1, $2)", tenant, now).Scan(&result))
	return result
}

func dueClosures(t *testing.T, s *dbtest.Server, now time.Time) []uuid.UUID {
	t.Helper()
	rows, err := connect(t, s.AppURL).Query(t.Context(), "SELECT due_tenant_closures($1, 100)", now)
	require.NoError(t, err)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	require.NoError(t, err)
	return ids
}

func TestClosedTenantPurgeMigration(t *testing.T) {
	s := dbtest.Start(t)
	super := connect(t, s.SuperuserURL)
	now := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)

	t.Run("borra la empresa cerrada con todas sus filas y registra el borrado", func(t *testing.T) {
		for _, template := range []string{"ferreteria", "ropa_calzado"} {
			closed := seedTenant(t, s, template, false)
			closeTenant(t, s, closed, now)
			require.Equal(t, 3, rowsOf(t, super, closed))

			require.Equal(t, "purged", purgeClosed(t, s, closed, now))
			require.Zero(t, rowsOf(t, super, closed), template)

			var raw []byte
			var purgedAt time.Time
			require.NoError(t, super.QueryRow(t.Context(),
				"SELECT rows_deleted, purged_at FROM tenant_purges WHERE purged_tenant_id = $1", closed).Scan(&raw, &purgedAt))
			var counts map[string]int
			require.NoError(t, json.Unmarshal(raw, &counts))
			require.Equal(t, map[string]int{"users": 1, "customer_segments": 1}, counts)
			require.True(t, now.Equal(purgedAt))
		}
	})

	t.Run("no borra antes de vencer la gracia ni una empresa activa", func(t *testing.T) {
		closing := seedTenant(t, s, "ferreteria", false)
		closeTenant(t, s, closing, now.Add(time.Hour))
		active := seedTenant(t, s, "ropa_calzado", false)

		require.Equal(t, "not_due", purgeClosed(t, s, closing, now))
		require.Equal(t, "not_due", purgeClosed(t, s, active, now))
		require.Equal(t, "not_found", purgeClosed(t, s, uuid.Must(uuid.NewV7()), now))
		require.Equal(t, 3, rowsOf(t, super, closing))
		require.Equal(t, 3, rowsOf(t, super, active))
		require.NotContains(t, dueClosures(t, s, now), closing)
		require.Contains(t, dueClosures(t, s, now.Add(time.Hour)), closing)
	})

	t.Run("aislamiento: borrar una empresa cerrada no toca otra", func(t *testing.T) {
		closed := seedTenant(t, s, "ferreteria", false)
		closeTenant(t, s, closed, now)
		other := seedTenant(t, s, "ferreteria", false)

		require.Equal(t, "purged", purgeClosed(t, s, closed, now))
		require.Equal(t, 3, rowsOf(t, super, other))
	})

	t.Run("app_user no lee el registro de borrados ni ve las empresas en cierre de otros", func(t *testing.T) {
		closeTenant(t, s, seedTenant(t, s, "generica", false), now.Add(24*time.Hour))
		app := connect(t, s.AppURL)
		_, err := app.Exec(t.Context(), "SELECT count(*) FROM tenant_purges")
		require.Error(t, err)
		var n int
		require.NoError(t, app.QueryRow(t.Context(), "SELECT count(*) FROM tenants").Scan(&n))
		require.Zero(t, n)
	})

	t.Run("una empresa en cierre exige su cierre completo", func(t *testing.T) {
		tenant := seedTenant(t, s, "papeleria", false)
		_, err := super.Exec(t.Context(), "UPDATE tenants SET status = 'closing' WHERE id = $1", tenant)
		require.Error(t, err)
		_, err = super.Exec(t.Context(), "UPDATE tenants SET purge_after = now() WHERE id = $1", tenant)
		require.Error(t, err)
	})
}

func TestExpiredDataExportsMigration(t *testing.T) {
	s := dbtest.Start(t)
	super := connect(t, s.SuperuserURL)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)

	export := func(tenant uuid.UUID, status string, expiresAt time.Time) uuid.UUID {
		id := uuid.Must(uuid.NewV7())
		_, err := super.Exec(t.Context(), `
			INSERT INTO data_exports (tenant_id, id, requested_by, status, requested_at, expires_at, size)
			VALUES ($1, $2, (SELECT id FROM users WHERE tenant_id = $1 LIMIT 1), $3, $4, $5, 10)`,
			tenant, id, status, expiresAt.Add(-7*24*time.Hour), expiresAt)
		require.NoError(t, err)
		return id
	}

	t.Run("encuentra las exportaciones listas y vencidas de todas las empresas", func(t *testing.T) {
		a, b := seedTenant(t, s, "ferreteria", false), seedTenant(t, s, "ropa_calzado", false)
		expiredA := export(a, "ready", now.Add(-time.Hour))
		expiredB := export(b, "ready", now)
		export(a, "ready", now.Add(time.Hour))
		export(b, "expired", now.Add(-24*time.Hour))

		rows, err := connect(t, s.AppURL).Query(t.Context(), "SELECT tenant_id, export_id FROM expired_data_exports($1, 100)", now)
		require.NoError(t, err)
		type ref struct{ Tenant, Export uuid.UUID }
		got, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ref])
		require.NoError(t, err)
		require.ElementsMatch(t, []ref{{a, expiredA}, {b, expiredB}}, got)
	})

	t.Run("una empresa tiene una sola exportación pendiente a la vez", func(t *testing.T) {
		tenant := seedTenant(t, s, "tienda", false)
		export(tenant, "pending", now)
		_, err := super.Exec(t.Context(), `
			INSERT INTO data_exports (tenant_id, id, requested_by, status, requested_at)
			VALUES ($1, $2, (SELECT id FROM users WHERE tenant_id = $1 LIMIT 1), 'pending', now())`,
			tenant, uuid.Must(uuid.NewV7()))
		require.Error(t, err)
	})
}

func TestDataExportAndClosureMigrationDown(t *testing.T) {
	t.Run("se revierte y se vuelve a aplicar", func(t *testing.T) {
		s := dbtest.StartAt(t, dataExportAndClosureAdded)
		seedTenant(t, s, "ferreteria", false)

		s.MigrateDownTo(t, dataExportAndClosureAdded-1)
		s.MigrateTo(t, dataExportAndClosureAdded)
	})
}
