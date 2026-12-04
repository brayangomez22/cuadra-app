package httpadapter_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/app"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/auth"
)

func TestTenantClosure(t *testing.T) {
	asOwner := func(p app.Profile, method, body string) *http.Request {
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, "/api/v1/tenant/closure", reader)
		req.Header.Set("Content-Type", "application/json")
		return req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{TenantID: p.Tenant.ID(), UserID: p.User.ID(), Role: "owner"}))
	}
	requestedAt := time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC)

	t.Run("pide el cierre con el nombre y la contraseña y responde cuándo se borra", func(t *testing.T) {
		p := profile(t, domain.RoleOwner)
		var got app.ClosureRequest
		var actor app.Actor
		uc := &stubUseCases{closure: func(a app.Actor, in app.ClosureRequest) (domain.Closure, error) {
			actor, got = a, in
			return domain.Closure{RequestedBy: a.UserID, RequestedAt: requestedAt, PurgeAfter: requestedAt.Add(domain.ClosureGracePeriod)}, nil
		}}
		rec := serve(t, uc, asOwner(p, http.MethodPost, `{"company_name":"Ferretería El Tornillo","password":"secreta-123"}`))

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, app.ClosureRequest{CompanyName: "Ferretería El Tornillo", Password: "secreta-123"}, got)
		require.Equal(t, p.Tenant.ID(), actor.TenantID)
		require.JSONEq(t, `{"requested_at":"2026-11-23T15:00:00Z","purge_after":"2026-12-23T15:00:00Z"}`, rec.Body.String())
	})

	t.Run("traduce los errores del cierre", func(t *testing.T) {
		p := profile(t, domain.RoleOwner)
		for err, want := range map[error]struct {
			status int
			code   string
		}{
			domain.ErrClosureConfirmation:                {http.StatusUnprocessableEntity, "closure_confirmation_mismatch"},
			domain.ErrWrongPassword:                      {http.StatusUnprocessableEntity, "wrong_password"},
			domain.ErrDemoTenantClosure:                  {http.StatusConflict, "demo_tenant_closure"},
			domain.ErrAlreadyClosing:                     {http.StatusConflict, "already_closing"},
			domain.ErrClosureOwnerOnly:                   {http.StatusForbidden, "closure_owner_only"},
			&app.RateLimitError{RetryAfter: time.Minute}: {http.StatusTooManyRequests, "too_many_requests"},
		} {
			uc := &stubUseCases{closure: func(app.Actor, app.ClosureRequest) (domain.Closure, error) { return domain.Closure{}, err }}
			rec := serve(t, uc, asOwner(p, http.MethodPost, `{"company_name":"x","password":"y"}`))
			require.Equal(t, want.status, rec.Code, err.Error())
			require.Contains(t, rec.Body.String(), `"code":"`+want.code+`"`)
		}
	})

	t.Run("cancelar el cierre responde 204, y 409 si no había cierre", func(t *testing.T) {
		p := profile(t, domain.RoleOwner)
		uc := &stubUseCases{cancel: func(app.Actor) error { return nil }}
		require.Equal(t, http.StatusNoContent, serve(t, uc, asOwner(p, http.MethodDelete, "")).Code)

		uc.cancel = func(app.Actor) error { return domain.ErrNotClosing }
		rec := serve(t, uc, asOwner(p, http.MethodDelete, ""))
		require.Equal(t, http.StatusConflict, rec.Code)
		require.Contains(t, rec.Body.String(), `"code":"not_closing"`)
	})
}
