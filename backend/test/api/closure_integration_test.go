//go:build integration

package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/platform/dbtest"
)

const closureBody = `{"company_name":"ferretería el tornillo","password":"clave-segura-123"}`

func TestAccountClosure(t *testing.T) {
	f := exportFlow(t, "ana@cierre.co")
	do, owner := f.do, f.ownerToken

	t.Run("el cierre exige el nombre de la empresa y la contraseña del dueño", func(t *testing.T) {
		rec := do(t, http.MethodPost, "/api/v1/tenant/closure", `{"company_name":"Otra","password":"clave-segura-123"}`, owner)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), "closure_confirmation_mismatch")
		rec = do(t, http.MethodPost, "/api/v1/tenant/closure", closureBody, f.cashierToken)
		require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	})

	t.Run("durante el cierre el dueño solo puede exportar, ver /me y cancelar", func(t *testing.T) {
		rec := do(t, http.MethodPost, "/api/v1/tenant/closure", closureBody, owner)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

		require.Equal(t, http.StatusUnauthorized, do(t, http.MethodGet, "/api/v1/products", "", f.cashierToken).Code,
			"los demás usuarios pierden la sesión en su siguiente request")
		rec = do(t, http.MethodGet, "/api/v1/me", "", owner)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"account_closure":`)
		rec = do(t, http.MethodGet, "/api/v1/products", "", owner)
		require.Equal(t, http.StatusForbidden, rec.Code)
		require.Contains(t, rec.Body.String(), "account_closing")
		require.Equal(t, "ready", readyExport(t, f).Status)

		require.Equal(t, http.StatusNoContent, do(t, http.MethodDelete, "/api/v1/tenant/closure", "", owner).Code)
		require.Equal(t, http.StatusOK, do(t, http.MethodGet, "/api/v1/products", "", f.cashierToken).Code)
		require.Equal(t, http.StatusOK, do(t, http.MethodGet, "/api/v1/products", "", owner).Code)
	})
}

// purgeClosedArgs is the identity module's daily purge, by its kind: the
// test enqueues it as the schedule would.
type purgeClosedArgs struct{}

func (purgeClosedArgs) Kind() string { return "identity.purge_closed_tenants" }

func TestClosedTenantPurge(t *testing.T) {
	handler, tokens, jobClient := newAPIWithJobs(t)
	closing := &salesFlow{handler: handler, tokens: tokens}
	closing.setUp(t, "ana@borrado.co")
	disableCashSession(t, closing)
	rec := closing.do(t, http.MethodPost, "/api/v1/sales", closing.saleBody("1", "35700"), closing.ownerToken)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	kept := &salesFlow{handler: handler, tokens: tokens}
	kept.setUp(t, "otra@borrado.co")
	require.NoError(t, jobClient.Start(t.Context()))
	t.Cleanup(func() { _ = jobClient.Stop(t.Context()) })

	super, err := pgx.Connect(t.Context(), dbtest.Shared(t).SuperuserURL)
	require.NoError(t, err)
	t.Cleanup(func() { _ = super.Close(context.Background()) })

	rec = closing.do(t, http.MethodPost, "/api/v1/tenant/closure", closureBody, closing.ownerToken)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	keptRows := tenantRows(t, super, kept.tenantID)
	require.NotZero(t, tenantRows(t, super, closing.tenantID))

	t.Run("el borrado no deja filas del tenant en ninguna tabla con tenant_id y queda registrado", func(t *testing.T) {
		_, err := super.Exec(t.Context(), "UPDATE tenants SET purge_after = now() - interval '1 minute' WHERE id = $1", closing.tenantID)
		require.NoError(t, err)
		tx, err := super.Begin(t.Context())
		require.NoError(t, err)
		_, err = jobClient.InsertTx(t.Context(), tx, purgeClosedArgs{}, &river.InsertOpts{})
		require.NoError(t, err)
		require.NoError(t, tx.Commit(t.Context()))

		require.Eventually(t, func() bool { return tenantRows(t, super, closing.tenantID) == 0 }, 30*time.Second, 100*time.Millisecond)
		var purged int
		require.NoError(t, super.QueryRow(t.Context(), "SELECT count(*) FROM tenant_purges WHERE purged_tenant_id = $1", closing.tenantID).Scan(&purged))
		require.Equal(t, 1, purged)
		require.Equal(t, http.StatusUnauthorized, closing.do(t, http.MethodGet, "/api/v1/me", "", closing.ownerToken).Code)
	})

	t.Run("el borrado de un tenant no toca los datos de otro", func(t *testing.T) {
		require.Equal(t, keptRows, tenantRows(t, super, kept.tenantID))
		require.Equal(t, http.StatusOK, kept.do(t, http.MethodGet, "/api/v1/products", "", kept.ownerToken).Code)
	})
}

// tenantRows counts the tenant's rows in every table with a tenant_id, and
// its tenants row, as the superuser (which bypasses Row-Level Security).
func tenantRows(t *testing.T, super *pgx.Conn, tenant uuid.UUID) int {
	t.Helper()
	rows, err := super.Query(t.Context(), `
		SELECT c.relname FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = c.oid
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p') AND a.attname = 'tenant_id' AND NOT a.attisdropped`)
	require.NoError(t, err)
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	total := 0
	for _, table := range append(tables, "tenants") {
		column := "tenant_id"
		if table == "tenants" {
			column = "id"
		}
		var n int
		require.NoError(t, super.QueryRow(t.Context(),
			"SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()+" WHERE "+column+" = $1", tenant).Scan(&n))
		total += n
	}
	return total
}
