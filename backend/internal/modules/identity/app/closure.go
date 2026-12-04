package app

import (
	"context"
	"errors"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/usecase"
)

// ClosureRequest is what the owner types to close the account: the
// company's name and their password.
type ClosureRequest struct{ CompanyName, Password string }

// RequestClosure starts closing the actor's tenant (domain.Tenant.RequestClosure):
// from now on only its owner can enter, to download the data or cancel,
// and the data is deleted after the grace period. Only the owner may ask
// (domain.ErrClosureOwnerOnly), with their password (domain.ErrWrongPassword),
// whose attempts count in the login's limit per email.
func (s *Service) RequestClosure(ctx context.Context, a Actor, in ClosureRequest) (_ domain.Closure, err error) {
	ctx, span := s.startSpan(ctx, "RequestClosure")
	defer func() { usecase.End(span, err) }()
	span.SetAttributes(a.attrs()...)

	tenant, err := s.ownerTenant(ctx, a, in.Password)
	if err != nil {
		return domain.Closure{}, err
	}
	if err := tenant.RequestClosure(a.UserID, in.CompanyName, s.Now()); err != nil {
		return domain.Closure{}, err
	}
	if err := s.Tenants.Update(ctx, tenant); err != nil {
		return domain.Closure{}, err
	}
	closure, _ := tenant.Closure()
	s.closures.Add(ctx, 1, metric.WithAttributes(attribute.String("action", "requested")))
	s.Logger.InfoContext(ctx, "account closure requested", slog.Time("purge_after", closure.PurgeAfter))
	return closure, nil
}

// CancelClosure makes the actor's closing tenant active again, with all
// its data and users. Only the owner may cancel (domain.ErrClosureOwnerOnly).
func (s *Service) CancelClosure(ctx context.Context, a Actor) (err error) {
	ctx, span := s.startSpan(ctx, "CancelClosure")
	defer func() { usecase.End(span, err) }()
	span.SetAttributes(a.attrs()...)

	if err := s.requireOwner(ctx, a); err != nil {
		return err
	}
	tenant, err := s.Tenants.GetByID(ctx, a.TenantID)
	if err != nil {
		return err
	}
	if err := tenant.CancelClosure(); err != nil {
		return err
	}
	if err := s.Tenants.Update(ctx, tenant); err != nil {
		return err
	}
	s.closures.Add(ctx, 1, metric.WithAttributes(attribute.String("action", "canceled")))
	s.Logger.InfoContext(ctx, "account closure canceled")
	return nil
}

// ownerTenant returns the actor's tenant once their password is checked:
// only its owner may close it.
func (s *Service) ownerTenant(ctx context.Context, a Actor, password string) (*domain.Tenant, error) {
	user, err := s.Users.GetByID(ctx, a.TenantID, a.UserID)
	if err != nil {
		return nil, err
	}
	if user.Role() != domain.RoleOwner {
		return nil, domain.ErrClosureOwnerOnly
	}
	if ok, retryAfter := s.EmailLimiter.Allow(normalizeEmailKey(user.Email().String())); !ok {
		return nil, &RateLimitError{RetryAfter: retryAfter}
	}
	ok, err := s.Hasher.Verify(password, user.PasswordHash())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.ErrWrongPassword
	}
	return s.Tenants.GetByID(ctx, a.TenantID)
}

// requireOwner returns domain.ErrClosureOwnerOnly unless the actor is the
// tenant's owner.
func (s *Service) requireOwner(ctx context.Context, a Actor) error {
	user, err := s.Users.GetByID(ctx, a.TenantID, a.UserID)
	switch {
	case err != nil:
		return err
	case user.Role() != domain.RoleOwner:
		return domain.ErrClosureOwnerOnly
	}
	return nil
}

// purgeBatch bounds the tenants one run deletes.
const closedPurgeBatch = 50

// PurgeClosedTenants deletes, in every tenant, those whose closure's grace
// period ended, with all their rows, and returns how many. Each tenant is
// read and checked before it goes, and the database checks it again.
func (s *Service) PurgeClosedTenants(ctx context.Context) (_ int, err error) {
	ctx, span := s.spans.Start(ctx, "PurgeClosedTenants")
	defer func() { usecase.End(span, err) }()

	now := s.Now()
	ids, err := s.Closures.DueClosures(ctx, now, closedPurgeBatch)
	if err != nil {
		return 0, err
	}
	purged := 0
	for _, id := range ids {
		tenant, err := s.Tenants.GetByID(ctx, id)
		if err != nil {
			return purged, err
		}
		if !tenant.PurgeDue(now) {
			continue
		}
		switch err := s.Closures.PurgeClosed(ctx, id, now); {
		case errors.Is(err, domain.ErrNotClosing):
			continue
		case err != nil:
			return purged, err
		}
		purged++
		s.tenantsPurged.Add(ctx, 1)
		s.Logger.InfoContext(ctx, "closed tenant purged", slog.String("purged_tenant_id", id.String()))
	}
	span.SetAttributes(attribute.Int("identity.tenants_purged", purged))
	return purged, nil
}
