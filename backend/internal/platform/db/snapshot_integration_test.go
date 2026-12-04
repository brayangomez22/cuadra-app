//go:build integration

package db_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/platform/dbtest"
)

func TestWithTenantSnapshot(t *testing.T) {
	t.Run("lee con el tenant, en solo lectura y en una instantánea", func(t *testing.T) {
		d := dbtest.New(t)
		tenantID := uuid.Must(uuid.NewV7())

		err := d.WithTenantSnapshot(t.Context(), tenantID, func(tx pgx.Tx) error {
			got, err := currentTenant(t.Context(), tx)
			require.NoError(t, err)
			require.Equal(t, tenantID.String(), got)

			var isolation, readOnly string
			require.NoError(t, tx.QueryRow(t.Context(), "SHOW transaction_isolation").Scan(&isolation))
			require.NoError(t, tx.QueryRow(t.Context(), "SHOW transaction_read_only").Scan(&readOnly))
			require.Equal(t, "repeatable read", isolation)
			require.Equal(t, "on", readOnly)
			return nil
		})
		require.NoError(t, err)
	})

	t.Run("no deja escribir", func(t *testing.T) {
		d := dbtest.New(t)
		err := d.WithTenantSnapshot(t.Context(), uuid.Must(uuid.NewV7()), func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), "CREATE TEMP TABLE x (id int)")
			return err
		})
		require.Error(t, err, "una transacción de solo lectura no escribe")
	})

	t.Run("rechaza un tenant vacío", func(t *testing.T) {
		d := dbtest.New(t)
		require.Error(t, d.WithTenantSnapshot(t.Context(), uuid.Nil, func(pgx.Tx) error { return nil }))
	})
}
