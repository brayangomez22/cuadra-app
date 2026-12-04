package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/db"
)

// closureColumns are a tenant's closure as the tenants table stores it:
// NULL unless it is closing.
type closureColumns struct {
	requestedAt, purgeAfter *time.Time
	requestedBy             pgtype.UUID
}

func closureCols(t *domain.Tenant) closureColumns {
	c, ok := t.Closure()
	if !ok {
		return closureColumns{}
	}
	return closureColumns{
		requestedAt: &c.RequestedAt, purgeAfter: &c.PurgeAfter,
		requestedBy: pgtype.UUID{Bytes: c.RequestedBy, Valid: true},
	}
}

// closureFromRow is the stored closure, zero when the columns are NULL.
func closureFromRow(requestedAt *time.Time, requestedBy pgtype.UUID, purgeAfter *time.Time) domain.Closure {
	if requestedAt == nil || purgeAfter == nil || !requestedBy.Valid {
		return domain.Closure{}
	}
	return domain.Closure{RequestedAt: *requestedAt, RequestedBy: requestedBy.Bytes, PurgeAfter: *purgeAfter}
}

// The SECURITY DEFINER functions of migration 00041, written by hand like
// demoTenantsQuery: they run as demo_purge, outside any tenant.
const (
	dueClosuresQuery = `SELECT due_tenant_closures($1, $2)`
	purgeClosedQuery = `SELECT purge_closed_tenant($1, $2)`
)

// ClosedTenantRepository implements domain.ClosedTenantRepository.
type ClosedTenantRepository struct{ db *db.DB }

// NewClosedTenantRepository returns a ClosedTenantRepository on d.
func NewClosedTenantRepository(d *db.DB) *ClosedTenantRepository {
	return &ClosedTenantRepository{db: d}
}

// DueClosures returns the ids of the closing tenants whose grace period
// ended at now, the oldest first.
func (r *ClosedTenantRepository) DueClosures(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	var out []uuid.UUID
	// Not a tenant transaction: the tenants are what it looks for.
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, dueClosuresQuery, now, limit)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("identity: find due closures: %w", err)
	}
	return out, nil
}

// PurgeClosed deletes the tenant with all its rows, and records it, in one
// transaction; domain.ErrNotClosing if its closure is not due (nothing is
// deleted) and domain.ErrTenantNotFound if it does not exist.
func (r *ClosedTenantRepository) PurgeClosed(ctx context.Context, id uuid.UUID, now time.Time) error {
	var result string
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, purgeClosedQuery, id, now).Scan(&result)
	})
	if err != nil {
		return fmt.Errorf("identity: purge closed tenant: %w", err)
	}
	switch result {
	case "purged":
		return nil
	case "not_due":
		return domain.ErrNotClosing
	case "not_found":
		return domain.ErrTenantNotFound
	}
	return fmt.Errorf("identity: purge closed tenant: unexpected result %q", result)
}
