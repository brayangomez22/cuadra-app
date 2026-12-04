package app_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/app"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
)

func TestRequestExport(t *testing.T) {
	t.Run("pedir una exportación la deja pendiente y encola su trabajo", func(t *testing.T) {
		e := newEnv(t)
		export, err := e.svc.RequestExport(t.Context(), e.owner)
		require.NoError(t, err)
		require.Equal(t, domain.StatusPending, export.Status())
		require.Equal(t, e.owner.UserID, export.RequestedBy())
		require.Equal(t, []uuid.UUID{export.ID()}, e.exports.queued)

		attrs := e.span(t, "dataexport.RequestExport")
		require.Equal(t, e.owner.TenantID.String(), attrs["tenant.id"].AsString())
		require.Equal(t, export.ID().String(), attrs["export.id"].AsString())
		require.Equal(t, int64(1), e.counter(t, "cuadra.dataexport.exports", "status", "requested"))
	})

	t.Run("solo hay una exportación en curso por empresa", func(t *testing.T) {
		e := newEnv(t)
		_, err := e.svc.RequestExport(t.Context(), e.owner)
		require.NoError(t, err)
		_, err = e.svc.RequestExport(t.Context(), e.owner)
		require.ErrorIs(t, err, domain.ErrExportInProgress)

		other := app.Actor{TenantID: uuid.Must(uuid.NewV7()), UserID: uuid.Must(uuid.NewV7())}
		_, err = e.svc.RequestExport(t.Context(), other)
		require.NoError(t, err, "otra empresa sí puede pedir la suya")
	})

	t.Run("lista las exportaciones de la empresa, la más reciente primero", func(t *testing.T) {
		e := newEnv(t)
		first, err := e.svc.RequestExport(t.Context(), e.owner)
		require.NoError(t, err)
		require.NoError(t, e.svc.RunExport(t.Context(), first.TenantID(), first.ID(), false))
		second, err := e.svc.RequestExport(t.Context(), e.owner)
		require.NoError(t, err)

		list, err := e.svc.ListExports(t.Context(), e.owner)
		require.NoError(t, err)
		require.Len(t, list, 2)
		require.Equal(t, second.ID(), list[0].ID())
		require.Equal(t, domain.StatusReady, list[1].Status())

		other := app.Actor{TenantID: uuid.Must(uuid.NewV7()), UserID: uuid.Must(uuid.NewV7())}
		none, err := e.svc.ListExports(t.Context(), other)
		require.NoError(t, err)
		require.Empty(t, none)
	})
}
