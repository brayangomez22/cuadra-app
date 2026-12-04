package app_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/app"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/domain"
)

// closing asks for the closure of the staff's tenant.
func (e *env) closing(t *testing.T, s staff) domain.Closure {
	t.Helper()
	closure, err := e.svc.RequestClosure(t.Context(), s.ownerActor, app.ClosureRequest{CompanyName: s.tenant.Name(), Password: validPassword})
	require.NoError(t, err)
	return closure
}

func TestRequestClosure(t *testing.T) {
	t.Run("el dueño pide el cierre con el nombre de la empresa y su contraseña", func(t *testing.T) {
		e := newEnv(t)
		s := e.seedStaff(t)
		closure := e.closing(t, s)
		require.Equal(t, s.owner.ID(), closure.RequestedBy)
		require.Equal(t, e.clock.Now().Add(domain.ClosureGracePeriod), closure.PurgeAfter)

		stored, err := e.tenants.GetByID(t.Context(), s.tenant.ID())
		require.NoError(t, err)
		require.True(t, stored.IsClosing())
		require.Contains(t, e.span(t, "identity.RequestClosure").Attributes(), attribute.String("tenant.id", s.tenant.ID().String()))
		require.Equal(t, int64(1), e.counter(t, "cuadra.identity.closures", "action", "requested"))
	})

	t.Run("solo el dueño pide el cierre", func(t *testing.T) {
		e := newEnv(t)
		s := e.seedStaff(t)
		_, err := e.svc.RequestClosure(t.Context(), s.adminActor, app.ClosureRequest{CompanyName: s.tenant.Name(), Password: validPassword})
		require.ErrorIs(t, err, domain.ErrClosureOwnerOnly)
	})

	t.Run("el cierre exige el nombre exacto de la empresa y la contraseña", func(t *testing.T) {
		e := newEnv(t)
		s := e.seedStaff(t)
		_, err := e.svc.RequestClosure(t.Context(), s.ownerActor, app.ClosureRequest{CompanyName: "Otra", Password: validPassword})
		require.ErrorIs(t, err, domain.ErrClosureConfirmation)
		_, err = e.svc.RequestClosure(t.Context(), s.ownerActor, app.ClosureRequest{CompanyName: s.tenant.Name(), Password: "equivocada-123"})
		require.ErrorIs(t, err, domain.ErrWrongPassword)

		stored, err := e.tenants.GetByID(t.Context(), s.tenant.ID())
		require.NoError(t, err)
		require.True(t, stored.IsActive())
	})

	t.Run("adivinar la contraseña del cierre cuenta en el límite por correo", func(t *testing.T) {
		e := newEnv(t)
		s := e.seedStaff(t)
		e.emailLimiter.denied["duena@negocio.co"] = true
		_, err := e.svc.RequestClosure(t.Context(), s.ownerActor, app.ClosureRequest{CompanyName: s.tenant.Name(), Password: validPassword})
		var limited *app.RateLimitError
		require.ErrorAs(t, err, &limited)
	})
}

func TestClosureAccess(t *testing.T) {
	t.Run("al pedir el cierre los demás usuarios pierden la sesión y el dueño queda en cierre", func(t *testing.T) {
		e := newEnv(t)
		s := e.seedStaff(t)
		access, err := e.svc.CurrentAccess(t.Context(), s.tenant.ID(), s.cashier.ID())
		require.NoError(t, err)
		require.Equal(t, app.Access{Role: domain.RoleCashier}, access)

		e.closing(t, s)
		_, err = e.svc.CurrentAccess(t.Context(), s.tenant.ID(), s.cashier.ID())
		require.ErrorIs(t, err, domain.ErrUserNotFound)
		access, err = e.svc.CurrentAccess(t.Context(), s.tenant.ID(), s.owner.ID())
		require.NoError(t, err)
		require.Equal(t, app.Access{Role: domain.RoleOwner, Closing: true}, access)

		_, err = e.svc.Login(t.Context(), app.LoginInput{Email: "caja@negocio.co", Password: validPassword})
		require.ErrorIs(t, err, domain.ErrTenantSuspended)
		session, err := e.svc.Login(t.Context(), app.LoginInput{Email: "duena@negocio.co", Password: validPassword})
		require.NoError(t, err)
		require.True(t, session.Profile.Tenant.IsClosing())
	})

	t.Run("el access token de una empresa suspendida deja de servir de inmediato", func(t *testing.T) {
		e := newEnv(t)
		s := e.seedStaff(t)
		s.tenant.Suspend()
		require.NoError(t, e.tenants.Update(t.Context(), s.tenant))
		_, err := e.svc.CurrentAccess(t.Context(), s.tenant.ID(), s.owner.ID())
		require.ErrorIs(t, err, domain.ErrUserNotFound)
		require.Equal(t, int64(1), e.counter(t, "cuadra.identity.sessions_rejected", "reason", "tenant_suspended"))
	})

	t.Run("cancelar el cierre devuelve el acceso a todos", func(t *testing.T) {
		e := newEnv(t)
		s := e.seedStaff(t)
		e.closing(t, s)
		require.ErrorIs(t, e.svc.CancelClosure(t.Context(), s.adminActor), domain.ErrClosureOwnerOnly)
		require.NoError(t, e.svc.CancelClosure(t.Context(), s.ownerActor))

		access, err := e.svc.CurrentAccess(t.Context(), s.tenant.ID(), s.cashier.ID())
		require.NoError(t, err)
		require.False(t, access.Closing)
		require.Equal(t, int64(1), e.counter(t, "cuadra.identity.closures", "action", "canceled"))
		require.ErrorIs(t, e.svc.CancelClosure(t.Context(), s.ownerActor), domain.ErrNotClosing)
	})
}

func TestPurgeClosedTenants(t *testing.T) {
	t.Run("borra las empresas cuya gracia venció y no las que siguen en gracia", func(t *testing.T) {
		e := newEnv(t)
		due := e.seedStaff(t)
		e.closing(t, due)

		e.clock.now = e.clock.now.Add(10 * 24 * time.Hour)
		other, owner := e.seed(t, "dueno@almacen.co", validPassword, domain.RoleOwner)
		_, err := e.svc.RequestClosure(t.Context(), app.Actor{TenantID: other.ID(), UserID: owner.ID()},
			app.ClosureRequest{CompanyName: other.Name(), Password: validPassword})
		require.NoError(t, err)

		e.clock.now = e.clock.now.Add(20 * 24 * time.Hour)
		purged, err := e.svc.PurgeClosedTenants(t.Context())
		require.NoError(t, err)
		require.Equal(t, 1, purged)
		require.Equal(t, []uuid.UUID{due.tenant.ID()}, e.closures.purged)
		_, err = e.tenants.GetByID(t.Context(), other.ID())
		require.NoError(t, err, "la otra sigue en gracia")
		require.Equal(t, int64(1), e.counter(t, "cuadra.identity.tenants_purged", "", ""))
		e.span(t, "identity.PurgeClosedTenants")
	})
}
