//go:build integration

package postgres_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
)

func TestExportRepository(t *testing.T) {
	f := newFixture(t)

	t.Run("guarda la exportación pendiente y encola su trabajo, una a la vez", func(t *testing.T) {
		tenant, user := f.seed(t, "Ferretería El Tornillo", "ferreteria")
		e := f.pending(t, tenant, user)
		require.Contains(t, f.queued, e.ID())

		again, err := domain.NewExport(tenant, user, now)
		require.NoError(t, err)
		require.ErrorIs(t, f.exports.Create(t.Context(), again), domain.ErrExportInProgress)
		require.NotContains(t, f.queued, again.ID(), "sin la exportación no queda trabajo")
	})

	t.Run("guarda el estado final y lista la más reciente primero", func(t *testing.T) {
		tenant, user := f.seed(t, "Almacén La Moda", "ropa_calzado")
		first := f.pending(t, tenant, user)
		require.NoError(t, first.Complete(4096, now.Add(time.Minute)))
		require.NoError(t, f.exports.Save(t.Context(), first))
		second := f.pending(t, tenant, user)

		got, err := f.exports.Get(t.Context(), tenant, first.ID())
		require.NoError(t, err)
		require.Equal(t, first.Snapshot().ExpiresAt, got.ExpiresAt().UTC())
		require.Equal(t, domain.StatusReady, got.Status())
		require.Equal(t, int64(4096), got.Size())

		list, err := f.exports.List(t.Context(), tenant, 20)
		require.NoError(t, err)
		require.Len(t, list, 2)
		require.Equal(t, second.ID(), list[0].ID())
	})

	t.Run("encuentra las exportaciones vencidas de todas las empresas", func(t *testing.T) {
		tenant, user := f.seed(t, "Ferretería Norte", "ferreteria")
		e := f.pending(t, tenant, user)
		require.NoError(t, e.Complete(10, now))
		require.NoError(t, f.exports.Save(t.Context(), e))

		refs, err := f.exports.Expired(t.Context(), e.ExpiresAt(), 1000)
		require.NoError(t, err)
		require.Contains(t, refs, domain.ExportRef{TenantID: tenant, ExportID: e.ID()})
		refs, err = f.exports.Expired(t.Context(), e.ExpiresAt().Add(-time.Second), 1000)
		require.NoError(t, err)
		require.NotContains(t, refs, domain.ExportRef{TenantID: tenant, ExportID: e.ID()})
	})

	t.Run("aislamiento: otra empresa no ve ni modifica la exportación", func(t *testing.T) {
		a, userA := f.seed(t, "Ferretería A", "ferreteria")
		b, _ := f.seed(t, "Almacén B", "ropa_calzado")
		e := f.pending(t, a, userA)

		_, err := f.exports.Get(t.Context(), b, e.ID())
		require.ErrorIs(t, err, domain.ErrExportNotFound)
		list, err := f.exports.List(t.Context(), b, 20)
		require.NoError(t, err)
		require.Empty(t, list)

		forged, err := domain.RestoreExport(domain.Snapshot{ID: e.ID(), TenantID: b, RequestedBy: uuid.Must(uuid.NewV7()), Status: domain.StatusFailed, RequestedAt: now})
		require.NoError(t, err)
		require.ErrorIs(t, f.exports.Save(t.Context(), forged), domain.ErrExportNotFound)
	})
}

func TestChunkStore(t *testing.T) {
	f := newFixture(t)

	t.Run("guarda las partes en orden, las lee una a una y las borra", func(t *testing.T) {
		tenant, user := f.seed(t, "Ferretería El Tornillo", "ferreteria")
		e := f.pending(t, tenant, user)
		for i, part := range []string{"PK", "contenido", "fin"} {
			require.NoError(t, f.chunks.Append(t.Context(), tenant, e.ID(), int32(i), []byte(part)))
		}
		var got []string
		require.NoError(t, f.chunks.Each(t.Context(), tenant, e.ID(), func(p []byte) error {
			got = append(got, string(p))
			return nil
		}))
		require.Equal(t, []string{"PK", "contenido", "fin"}, got)

		require.NoError(t, f.chunks.Clear(t.Context(), tenant, e.ID()))
		got = nil
		require.NoError(t, f.chunks.Each(t.Context(), tenant, e.ID(), func(p []byte) error {
			got = append(got, string(p))
			return nil
		}))
		require.Empty(t, got)
	})

	t.Run("aislamiento: otra empresa no lee ni borra las partes", func(t *testing.T) {
		a, userA := f.seed(t, "Ferretería A", "ferreteria")
		b, _ := f.seed(t, "Almacén B", "ropa_calzado")
		e := f.pending(t, a, userA)
		require.NoError(t, f.chunks.Append(t.Context(), a, e.ID(), 0, []byte("secreto")))

		read := 0
		require.NoError(t, f.chunks.Each(t.Context(), b, e.ID(), func([]byte) error { read++; return nil }))
		require.Zero(t, read)
		require.NoError(t, f.chunks.Clear(t.Context(), b, e.ID()))
		require.NoError(t, f.chunks.Each(t.Context(), a, e.ID(), func([]byte) error { read++; return nil }))
		require.Equal(t, 1, read)
	})
}
