// Package postgres implements the identity repositories on PostgreSQL. Every
// operation runs in db.WithTenantTx, so Row-Level Security limits it to one
// tenant even if a query forgets its filter.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/adapters/postgres/sqlcgen"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/db"
)

// TenantRepository implements domain.TenantRepository. A tenant is scoped to
// itself: its id is the transaction's tenant.
type TenantRepository struct{ db *db.DB }

// NewTenantRepository returns a TenantRepository on d.
func NewTenantRepository(d *db.DB) *TenantRepository { return &TenantRepository{db: d} }

// Create stores a new tenant.
func (r *TenantRepository) Create(ctx context.Context, t *domain.Tenant) error {
	err := r.db.WithTenantTx(ctx, t.ID(), func(tx pgx.Tx) error {
		return createTenant(ctx, sqlcgen.New(tx), t)
	})
	if err != nil {
		return fmt.Errorf("identity: create tenant: %w", err)
	}
	return nil
}

// CreateWithOwner stores a new tenant and its first user and calls setUp, in
// one transaction scoped to the new tenant: either all of it is stored or
// nothing is. setUp gets a context that carries the transaction, so the
// other modules' repositories join it.
func (r *TenantRepository) CreateWithOwner(ctx context.Context, t *domain.Tenant, owner *domain.User, setUp func(context.Context) error) error {
	// setUpErr keeps the other modules' error apart from the database
	// errors, which are translated and wrapped.
	var setUpErr error
	err := r.db.InTenantTx(ctx, t.ID(), func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := createTenant(ctx, q, t); err != nil {
			return err
		}
		if err := createUser(ctx, q, owner); err != nil {
			return err
		}
		setUpErr = setUp(ctx)
		return setUpErr
	})
	switch {
	case setUpErr != nil:
		return setUpErr
	case db.Violates(err, db.UniqueViolation, usersEmailKey):
		return domain.ErrEmailTaken
	case err != nil:
		return fmt.Errorf("identity: create tenant with owner: %w", err)
	}
	return nil
}

func createTenant(ctx context.Context, q *sqlcgen.Queries, t *domain.Tenant) error {
	return q.CreateTenant(ctx, sqlcgen.CreateTenantParams{
		ID:               t.ID(),
		Name:             t.Name(),
		Nit:              t.NIT().String(),
		Status:           string(t.Status()),
		BusinessTemplate: t.BusinessTemplate(),
		DefaultTaxRate:   t.DefaultTaxRate(),
		Address:          t.Contact().Address(),
		City:             t.Contact().City(),
		Phone:            t.Contact().Phone(),
		Demo:             t.IsDemo(),
		CreatedAt:        t.CreatedAt(),
		AnalyticsConsent: t.AnalyticsConsent(),
	})
}

// GetByID returns domain.ErrTenantNotFound when the tenant does not exist.
func (r *TenantRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Tenant, error) {
	row, err := db.Read(ctx, r.db, id, func(tx pgx.Tx) (sqlcgen.GetTenantRow, error) {
		return sqlcgen.New(tx).GetTenant(ctx, id)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, domain.ErrTenantNotFound
	case err != nil:
		return nil, fmt.Errorf("identity: get tenant: %w", err)
	}
	return tenantFromRow(row)
}

// Update stores the name, status, default tax rate, contact and analytics
// consent;
// domain.ErrTenantNotFound if the tenant does not exist.
func (r *TenantRepository) Update(ctx context.Context, t *domain.Tenant) error {
	affected, err := db.Affected(ctx, r.db, t.ID(), func(tx pgx.Tx) (int64, error) {
		return sqlcgen.New(tx).UpdateTenant(ctx, sqlcgen.UpdateTenantParams{
			ID:                 t.ID(),
			Name:               t.Name(),
			Status:             string(t.Status()),
			DefaultTaxRate:     t.DefaultTaxRate(),
			Address:            t.Contact().Address(),
			City:               t.Contact().City(),
			Phone:              t.Contact().Phone(),
			MunicipalityCode:   nullable(t.Contact().MunicipalityCode()),
			AnalyticsConsent:   t.AnalyticsConsent(),
			ClosureRequestedAt: closureCols(t).requestedAt, ClosureRequestedBy: closureCols(t).requestedBy,
			PurgeAfter: closureCols(t).purgeAfter,
		})
	})
	switch {
	case db.Violates(err, db.ForeignKeyViolation, tenantsMunicipalityKey):
		return domain.ErrInvalidMunicipality
	case err != nil:
		return fmt.Errorf("identity: update tenant: %w", err)
	case affected == 0:
		return domain.ErrTenantNotFound
	}
	return nil
}

func tenantFromRow(row sqlcgen.GetTenantRow) (*domain.Tenant, error) {
	nit, err := domain.ParseNIT(row.Nit)
	if err != nil {
		return nil, fmt.Errorf("identity: tenant %s: stored NIT: %w", row.ID, err)
	}
	contact, err := domain.NewContact(row.Address, row.City, row.Phone)
	if err == nil {
		contact, err = contact.WithMunicipality(value(row.MunicipalityCode))
	}
	if err != nil {
		return nil, fmt.Errorf("identity: tenant %s: stored contact: %w", row.ID, err)
	}
	t, err := domain.RehydrateTenant(domain.TenantSnapshot{
		ID:               row.ID,
		Name:             row.Name,
		NIT:              nit,
		Status:           domain.TenantStatus(row.Status),
		BusinessTemplate: row.BusinessTemplate,
		DefaultTaxRate:   row.DefaultTaxRate,
		Contact:          contact,
		Demo:             row.Demo,
		CreatedAt:        row.CreatedAt,
		AnalyticsConsent: row.AnalyticsConsent,
		Closure:          closureFromRow(row.ClosureRequestedAt, row.ClosureRequestedBy, row.PurgeAfter),
	})
	if err != nil {
		return nil, fmt.Errorf("identity: tenant %s: %w", row.ID, err)
	}
	return t, nil
}

// nullable stores "" as NULL.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// value reads NULL as "".
func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
