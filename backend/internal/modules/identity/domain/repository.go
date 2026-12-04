package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// TenantRepository persists tenants. Implementations scope every operation to
// the tenant itself (Row-Level Security).
type TenantRepository interface {
	// Create stores a new tenant.
	Create(ctx context.Context, t *Tenant) error
	// GetByID returns ErrTenantNotFound when the tenant does not exist.
	GetByID(ctx context.Context, id uuid.UUID) (*Tenant, error)
	// Update stores the name, status and default tax rate; ErrTenantNotFound
	// if it does not exist.
	Update(ctx context.Context, t *Tenant) error
	// CreateWithOwner stores a new tenant and its first user and then calls
	// setUp, in one transaction: either all of it is stored or nothing is
	// (sign-up). setUp gets a context that carries the transaction, so the
	// other modules' writes join it.
	CreateWithOwner(ctx context.Context, t *Tenant, owner *User, setUp func(context.Context) error) error
}

// UserRepository persists users. Every read is scoped to tenantID: a user of
// another tenant is reported as ErrUserNotFound.
type UserRepository interface {
	// Create stores a new user; ErrEmailTaken if the email is already
	// registered in the tenant.
	Create(ctx context.Context, u *User) error
	// GetByID returns ErrUserNotFound when the user does not exist in tenantID.
	GetByID(ctx context.Context, tenantID, id uuid.UUID) (*User, error)
	// GetByEmail returns ErrUserNotFound when no user of tenantID has email.
	GetByEmail(ctx context.Context, tenantID uuid.UUID, email Email) (*User, error)
	// FirstByRole returns the oldest active user of tenantID with role;
	// ErrUserNotFound if it has none.
	FirstByRole(ctx context.Context, tenantID uuid.UUID, role Role) (*User, error)
	// Update stores the name, password hash, role and active flag;
	// ErrUserNotFound if the user does not exist in its tenant.
	Update(ctx context.Context, u *User) error
	// Names returns the name of each user of tenantID among ids; a missing
	// one is not the tenant's.
	Names(ctx context.Context, tenantID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error)
	// List returns every user of tenantID, active or not, by name.
	List(ctx context.Context, tenantID uuid.UUID) ([]*User, error)
	// LockActiveOwners counts the active owners of tenantID and locks them
	// until the transaction of ctx ends, so two concurrent changes cannot
	// both leave the tenant without an owner.
	LockActiveOwners(ctx context.Context, tenantID uuid.UUID) (int, error)
}

// LoginCandidate is a user registered with a given email, in some tenant.
type LoginCandidate struct {
	TenantID uuid.UUID
	UserID   uuid.UUID
}

// MaxLoginCandidates bounds how many tenants a login checks for one email,
// and with it the password hashes verified per attempt.
const MaxLoginCandidates = 10

// LoginDirectory finds the users registered with an email across tenants.
// It is the only cross-tenant read: it runs before the tenant is known and
// returns ids only, never user data.
type LoginDirectory interface {
	// FindByEmail returns at most MaxLoginCandidates candidates, ordered by
	// tenant id; none when the email is not registered.
	FindByEmail(ctx context.Context, email Email) ([]LoginCandidate, error)
}

// DemoTenantRepository finds and deletes the demonstration tenants. Finding
// crosses tenants (the reset runs with no tenant) and returns ids only.
type DemoTenantRepository interface {
	// FindByTemplate returns the ids of the demo tenants signed up with the
	// business template.
	FindByTemplate(ctx context.Context, template string) ([]uuid.UUID, error)
	// Purge deletes the tenant and every row it owns; ErrNotDemoTenant if it
	// is not a demo tenant and ErrTenantNotFound if it does not exist.
	Purge(ctx context.Context, id uuid.UUID) error
}

// ExpiredRefreshTokens finds and deletes the expired refresh tokens of every
// tenant, for the nightly purge (P07).
type ExpiredRefreshTokens interface {
	// TenantsWithExpired returns, across tenants, up to limit of those with
	// tokens expired before before: only their ids.
	TenantsWithExpired(ctx context.Context, before time.Time, limit int) ([]uuid.UUID, error)
	// DeleteExpired deletes the tenant's tokens expired before before and
	// returns how many.
	DeleteExpired(ctx context.Context, tenantID uuid.UUID, before time.Time) (int64, error)
}

// RefreshTokenRepository persists refresh tokens, scoped to their tenant.
type RefreshTokenRepository interface {
	// Create stores a new token.
	Create(ctx context.Context, t *RefreshToken) error
	// GetByHash returns ErrRefreshTokenNotFound when no token of tenantID
	// has hash.
	GetByHash(ctx context.Context, tenantID uuid.UUID, hash []byte) (*RefreshToken, error)
	// Rotate stores the revocation of old and the new token next in one
	// transaction. It returns ErrRefreshTokenReused, storing nothing, when old
	// was already revoked (a concurrent rotation won).
	Rotate(ctx context.Context, old, next *RefreshToken) error
	// RevokeFamily revokes every unrevoked token of the family and returns
	// how many it revoked. Idempotent.
	RevokeFamily(ctx context.Context, tenantID, familyID uuid.UUID, now time.Time) (int64, error)
	// RevokeUser revokes every unrevoked token of the user and returns how
	// many it revoked: all their sessions end. Idempotent.
	RevokeUser(ctx context.Context, tenantID, userID uuid.UUID, now time.Time) (int64, error)
}

// ClosedTenantRepository finds and deletes the tenants whose closure's
// grace period is over, for the daily purge.
type ClosedTenantRepository interface {
	// DueClosures returns, across tenants, up to limit closing tenants whose
	// grace period ended at now: only their ids.
	DueClosures(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error)
	// PurgeClosed deletes the tenant and every row with its tenant_id, and
	// records the deletion; ErrNotClosing (deleting nothing) unless it is
	// closing with its grace period ended at now.
	PurgeClosed(ctx context.Context, id uuid.UUID, now time.Time) error
}
