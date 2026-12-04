package httpadapter

import (
	"context"
	"errors"
	"math"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/adapters/http/identityapi"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/app"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/auth"
)

// ClosureUseCases close the company's account, or cancel the closure.
type ClosureUseCases interface {
	RequestClosure(ctx context.Context, a app.Actor, in app.ClosureRequest) (domain.Closure, error)
	CancelClosure(ctx context.Context, a app.Actor) error
}

// RequestTenantClosure starts closing the user's company.
func (h *Handler) RequestTenantClosure(ctx context.Context, req identityapi.RequestTenantClosureRequestObject) (identityapi.RequestTenantClosureResponseObject, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return identityapi.RequestTenantClosure401JSONResponse{UnauthorizedJSONResponse: identityapi.UnauthorizedJSONResponse(errorBody("unauthorized", unauthorizedMessage))}, nil
	}
	closure, err := h.uc.RequestClosure(ctx, app.Actor{TenantID: p.TenantID, UserID: p.UserID},
		app.ClosureRequest{CompanyName: req.Body.CompanyName, Password: req.Body.Password})
	var limited *app.RateLimitError
	switch {
	case errors.As(err, &limited):
		retryAfter := int(math.Ceil(limited.RetryAfter.Seconds()))
		return identityapi.RequestTenantClosure429JSONResponse{
			Body:    errorBody("too_many_requests", tooManyRequestsMessage),
			Headers: identityapi.RequestTenantClosure429ResponseHeaders{RetryAfter: &retryAfter},
		}, nil
	case err != nil:
		return nil, err
	}
	return identityapi.RequestTenantClosure200JSONResponse(tenantClosure(closure)), nil
}

// CancelTenantClosure makes the user's closing company active again.
func (h *Handler) CancelTenantClosure(ctx context.Context, _ identityapi.CancelTenantClosureRequestObject) (identityapi.CancelTenantClosureResponseObject, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return identityapi.CancelTenantClosure401JSONResponse{UnauthorizedJSONResponse: identityapi.UnauthorizedJSONResponse(errorBody("unauthorized", unauthorizedMessage))}, nil
	}
	if err := h.uc.CancelClosure(ctx, app.Actor{TenantID: p.TenantID, UserID: p.UserID}); err != nil {
		return nil, err
	}
	return identityapi.CancelTenantClosure204Response{}, nil
}

func tenantClosure(c domain.Closure) identityapi.TenantClosure {
	return identityapi.TenantClosure{RequestedAt: c.RequestedAt, PurgeAfter: c.PurgeAfter}
}

// accountClosure is the closure in progress of t for /me, nil without one.
func accountClosure(t *domain.Tenant) *identityapi.TenantClosure {
	c, ok := t.Closure()
	if !ok {
		return nil
	}
	out := tenantClosure(c)
	return &out
}
