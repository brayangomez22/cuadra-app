package domain_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/domain"
)

var closureAt = time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC)

func closableTenants(t *testing.T) map[string]*domain.Tenant {
	t.Helper()
	tenants := map[string]*domain.Tenant{}
	for template, name := range map[string]string{"ferreteria": "Ferretería El Tornillo", "ropa_calzado": "Almacén La Moda"} {
		tenant, err := domain.NewTenant(name, mustNIT(t, "900123456-8"), template, decimal.RequireFromString("0.19"), closureAt)
		require.NoError(t, err)
		tenants[template] = tenant
	}
	return tenants
}

func TestTenantRequestClosure(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())

	for template, tenant := range closableTenants(t) {
		t.Run("pedir el cierre deja la empresa en cierre con 30 días de gracia: "+template, func(t *testing.T) {
			require.NoError(t, tenant.RequestClosure(owner, "  "+tenant.Name()+" ", closureAt))
			require.Equal(t, domain.TenantClosing, tenant.Status())
			require.True(t, tenant.IsClosing())
			require.False(t, tenant.IsActive())
			closure, ok := tenant.Closure()
			require.True(t, ok)
			require.Equal(t, domain.Closure{RequestedBy: owner, RequestedAt: closureAt, PurgeAfter: closureAt.Add(30 * 24 * time.Hour)}, closure)
		})
	}

	t.Run("el nombre de confirmación no distingue mayúsculas pero debe ser el de la empresa", func(t *testing.T) {
		tenant := closableTenants(t)["ferreteria"]
		require.ErrorIs(t, tenant.RequestClosure(owner, "Ferretería", closureAt), domain.ErrClosureConfirmation)
		require.Equal(t, domain.TenantActive, tenant.Status())
		require.NoError(t, tenant.RequestClosure(owner, "FERRETERÍA EL TORNILLO", closureAt))
	})

	t.Run("una empresa demo no se puede cerrar", func(t *testing.T) {
		tenant := closableTenants(t)["ropa_calzado"]
		tenant.MarkDemo()
		require.ErrorIs(t, tenant.RequestClosure(owner, tenant.Name(), closureAt), domain.ErrDemoTenantClosure)
	})

	t.Run("no se pide el cierre dos veces ni de una empresa suspendida", func(t *testing.T) {
		tenants := closableTenants(t)
		closing := tenants["ferreteria"]
		require.NoError(t, closing.RequestClosure(owner, closing.Name(), closureAt))
		require.ErrorIs(t, closing.RequestClosure(owner, closing.Name(), closureAt), domain.ErrAlreadyClosing)

		suspended := tenants["ropa_calzado"]
		suspended.Suspend()
		require.ErrorIs(t, suspended.RequestClosure(owner, suspended.Name(), closureAt), domain.ErrTenantSuspended)
	})
}

func TestTenantCancelClosureAndPurge(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())

	t.Run("cancelar el cierre la reactiva", func(t *testing.T) {
		tenant := closableTenants(t)["ferreteria"]
		require.NoError(t, tenant.RequestClosure(owner, tenant.Name(), closureAt))
		require.NoError(t, tenant.CancelClosure())
		require.True(t, tenant.IsActive())
		_, ok := tenant.Closure()
		require.False(t, ok)
		require.ErrorIs(t, tenant.CancelClosure(), domain.ErrNotClosing)
	})

	t.Run("no se borra antes de vencer la gracia", func(t *testing.T) {
		tenant := closableTenants(t)["ropa_calzado"]
		require.False(t, tenant.PurgeDue(closureAt.Add(365*24*time.Hour)), "una empresa activa nunca se borra")
		require.NoError(t, tenant.RequestClosure(owner, tenant.Name(), closureAt))
		closure, _ := tenant.Closure()
		require.False(t, tenant.PurgeDue(closure.PurgeAfter.Add(-time.Second)))
		require.True(t, tenant.PurgeDue(closure.PurgeAfter))
	})

	t.Run("durante el cierre solo entra el dueño", func(t *testing.T) {
		tenant := closableTenants(t)["ferreteria"]
		for _, role := range []domain.Role{domain.RoleOwner, domain.RoleAdmin, domain.RoleCashier, domain.RoleWarehouse} {
			require.NoError(t, tenant.Admits(role), role)
		}
		require.NoError(t, tenant.RequestClosure(owner, tenant.Name(), closureAt))
		require.NoError(t, tenant.Admits(domain.RoleOwner))
		for _, role := range []domain.Role{domain.RoleAdmin, domain.RoleCashier, domain.RoleWarehouse} {
			require.ErrorIs(t, tenant.Admits(role), domain.ErrTenantSuspended, role)
		}
		tenant.Suspend()
		require.ErrorIs(t, tenant.Admits(domain.RoleOwner), domain.ErrTenantSuspended)
	})

	t.Run("una empresa en cierre se restaura con su cierre, y sin él es inválida", func(t *testing.T) {
		tenant := closableTenants(t)["ferreteria"]
		require.NoError(t, tenant.RequestClosure(owner, tenant.Name(), closureAt))
		closure, _ := tenant.Closure()
		snapshot := domain.TenantSnapshot{
			ID: tenant.ID(), Name: tenant.Name(), NIT: tenant.NIT(), Status: domain.TenantClosing,
			BusinessTemplate: tenant.BusinessTemplate(), DefaultTaxRate: tenant.DefaultTaxRate(),
			CreatedAt: tenant.CreatedAt(), Closure: closure,
		}
		stored, err := domain.RehydrateTenant(snapshot)
		require.NoError(t, err)
		require.True(t, stored.IsClosing())

		snapshot.Closure = domain.Closure{}
		_, err = domain.RehydrateTenant(snapshot)
		require.ErrorIs(t, err, domain.ErrInvalidTenantStatus)
	})
}
