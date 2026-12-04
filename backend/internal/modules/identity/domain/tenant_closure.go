package domain

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// ClosureGracePeriod is how long a closing tenant waits before its data is
// deleted: the owner can still download it or cancel the closure.
const ClosureGracePeriod = 30 * 24 * time.Hour

// Closure is a closure of the account in progress.
type Closure struct {
	RequestedBy uuid.UUID
	RequestedAt time.Time
	// PurgeAfter is when the tenant's data may be deleted.
	PurgeAfter time.Time
}

// isZero reports whether c is no closure.
func (c Closure) isZero() bool { return c == Closure{} }

// RequestClosure starts closing the account: the tenant stops operating
// (only its owner can still enter, to download its data or cancel) and its
// data is deleted after ClosureGracePeriod. confirmName must be the
// tenant's name, ignoring case and surrounding spaces, so a closure is
// never requested by accident. A demo tenant cannot be closed (it is reset
// every night), nor a suspended one (it would come back active if the
// owner canceled).
func (t *Tenant) RequestClosure(by uuid.UUID, confirmName string, at time.Time) error {
	switch {
	case t.demo:
		return ErrDemoTenantClosure
	case t.status == TenantClosing:
		return ErrAlreadyClosing
	case t.status != TenantActive:
		return ErrTenantSuspended
	case !strings.EqualFold(strings.TrimSpace(confirmName), t.name):
		return ErrClosureConfirmation
	}
	at = at.UTC()
	t.status = TenantClosing
	t.closure = Closure{RequestedBy: by, RequestedAt: at, PurgeAfter: at.Add(ClosureGracePeriod)}
	return nil
}

// CancelClosure makes a closing tenant active again, with all its data.
func (t *Tenant) CancelClosure() error {
	if t.status != TenantClosing {
		return ErrNotClosing
	}
	t.status = TenantActive
	t.closure = Closure{}
	return nil
}

// IsClosing reports whether the tenant's closure is in progress.
func (t *Tenant) IsClosing() bool { return t.status == TenantClosing }

// Closure returns the closure in progress, if any.
func (t *Tenant) Closure() (Closure, bool) { return t.closure, t.status == TenantClosing }

// PurgeDue reports whether the tenant's data may be deleted at now: it is
// closing and its grace period is over.
func (t *Tenant) PurgeDue(now time.Time) bool {
	return t.status == TenantClosing && !now.Before(t.closure.PurgeAfter)
}

// Admits returns nil if a user with role may use the tenant: anyone in an
// active tenant, only the owner in a closing one, nobody in a suspended
// one (ErrTenantSuspended).
func (t *Tenant) Admits(role Role) error {
	if t.status == TenantActive || (t.status == TenantClosing && role == RoleOwner) {
		return nil
	}
	return ErrTenantSuspended
}

// checkClosure checks a stored tenant has a closure exactly when it is
// closing.
func checkClosure(s TenantSnapshot) error {
	if (s.Status == TenantClosing) == s.Closure.isZero() {
		return ErrInvalidTenantStatus
	}
	return nil
}
