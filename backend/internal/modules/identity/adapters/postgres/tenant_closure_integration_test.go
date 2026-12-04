//go:build integration

package postgres_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/adapters/postgres"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/domain"
)

func TestTenantClosureRepository(t *testing.T) {
	f := newFixture(t)
	closures := postgres.NewClosedTenantRepository(f.db)

	// closing stores a tenant whose closure was requested at.
	closing := func(t *testing.T, at time.Time) *domain.Tenant {
		t.Helper()
		tenant := f.createTenant(t)
		owner := f.createUser(t, tenant.ID(), "dueno@negocio.test")
		require.NoError(t, tenant.RequestClosure(owner.ID(), tenant.Name(), at))
		require.NoError(t, f.tenants.Update(t.Context(), tenant))
		return tenant
	}

	t.Run("guarda y lee el cierre, y cancelarlo lo borra", func(t *testing.T) {
		tenant := closing(t, now)
		got, err := f.tenants.GetByID(t.Context(), tenant.ID())
		require.NoError(t, err)
		closure, ok := got.Closure()
		require.True(t, ok)
		want, _ := tenant.Closure()
		require.Equal(t, want, closure)

		require.NoError(t, got.CancelClosure())
		require.NoError(t, f.tenants.Update(t.Context(), got))
		active, err := f.tenants.GetByID(t.Context(), tenant.ID())
		require.NoError(t, err)
		require.True(t, active.IsActive())
		_, ok = active.Closure()
		require.False(t, ok)
	})

	t.Run("encuentra y borra solo las empresas cuya gracia venció", func(t *testing.T) {
		due := closing(t, now.Add(-40*24*time.Hour))
		waiting := closing(t, now)

		ids, err := closures.DueClosures(t.Context(), now, 100)
		require.NoError(t, err)
		require.Contains(t, ids, due.ID())
		require.NotContains(t, ids, waiting.ID())

		require.ErrorIs(t, closures.PurgeClosed(t.Context(), waiting.ID(), now), domain.ErrNotClosing)
		require.NoError(t, closures.PurgeClosed(t.Context(), due.ID(), now))
		_, err = f.tenants.GetByID(t.Context(), due.ID())
		require.ErrorIs(t, err, domain.ErrTenantNotFound)
		require.ErrorIs(t, closures.PurgeClosed(t.Context(), due.ID(), now), domain.ErrTenantNotFound)
	})

	t.Run("aislamiento: borrar una empresa cerrada no toca los usuarios de otra", func(t *testing.T) {
		due := closing(t, now.Add(-40*24*time.Hour))
		other := f.createTenant(t)
		user := f.createUser(t, other.ID(), "otra@negocio.test")

		require.NoError(t, closures.PurgeClosed(t.Context(), due.ID(), now))
		got, err := f.users.GetByID(t.Context(), other.ID(), user.ID())
		require.NoError(t, err)
		require.Equal(t, user.ID(), got.ID())
		_, err = f.users.GetByID(t.Context(), due.ID(), user.ID())
		require.ErrorIs(t, err, domain.ErrUserNotFound, "el usuario de otra empresa no se ve desde la cerrada")
	})
}
