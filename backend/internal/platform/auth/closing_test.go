package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/platform/auth"
)

// closingSessions marks every principal's tenant as closing.
type closingSessions struct{}

func (closingSessions) Current(_ context.Context, p auth.Principal) (auth.Principal, error) {
	p.Closing = true
	return p, nil
}

func TestEnforceWhileClosing(t *testing.T) {
	tenantID, userID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	policy := func(r *http.Request) (auth.Requirement, bool) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/me":
			return auth.Requirement{WhileClosing: true}, true
		case "POST /api/v1/data-exports":
			return auth.Requirement{Permission: "catalog:write", WhileClosing: true}, true
		case "POST /api/v1/sales":
			return auth.Requirement{Permission: "catalog:write"}, true
		case "GET /api/v1/products":
			return auth.Requirement{}, true
		}
		return auth.Requirement{}, false
	}
	serve := func(t *testing.T, sessions auth.Sessions, operation string) (int, string, bool) {
		t.Helper()
		h := newHarness(t)
		var r reached
		method, path, _ := strings.Cut(operation, " ")
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+h.token(t, tenantID, userID, "admin"))
		rec := h.serve(auth.Enforce(policy, h.jwt, sessions, can, h.log)(r.handler(h.log)), req)
		return rec.Code, rec.Body.String(), r.called
	}

	t.Run("durante el cierre solo pasan las operaciones marcadas", func(t *testing.T) {
		for _, op := range []string{"GET /api/v1/me", "POST /api/v1/data-exports"} {
			code, _, called := serve(t, closingSessions{}, op)
			require.Equal(t, http.StatusNoContent, code, op)
			require.True(t, called, op)
		}
		for _, op := range []string{"POST /api/v1/sales", "GET /api/v1/products", "GET /api/v1/desconocida"} {
			code, body, called := serve(t, closingSessions{}, op)
			require.Equal(t, http.StatusForbidden, code, op)
			require.Contains(t, body, `"code":"account_closing"`, op)
			require.False(t, called, op)
		}
	})

	t.Run("fuera del cierre la marca no cambia nada", func(t *testing.T) {
		code, _, called := serve(t, &fakeSessions{}, "GET /api/v1/products")
		require.Equal(t, http.StatusNoContent, code)
		require.True(t, called)
	})
}
