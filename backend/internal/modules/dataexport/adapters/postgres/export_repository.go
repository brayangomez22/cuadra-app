// Package postgres implements the data export's repositories on
// PostgreSQL: the exports and their parts, and the snapshot of a tenant's
// data that an export reads. Every query of the tenant's data runs within
// its tenant, under Row-Level Security.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/adapters/postgres/sqlcgen"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/db"
)

// onePendingIndex makes a tenant generate one export at a time.
const onePendingIndex = "data_exports_one_pending_idx"

// Enqueue queues the job that generates an export, in tx.
type Enqueue func(ctx context.Context, tx pgx.Tx, tenantID, exportID uuid.UUID) error

// ExportRepository implements domain.ExportRepository.
type ExportRepository struct {
	db      *db.DB
	enqueue Enqueue
}

// NewExportRepository returns an ExportRepository on d that queues each
// new export's job with enqueue.
func NewExportRepository(d *db.DB, enqueue Enqueue) *ExportRepository {
	return &ExportRepository{db: d, enqueue: enqueue}
}

// Create stores a pending export and queues its job in one transaction:
// if either fails, neither happens.
func (r *ExportRepository) Create(ctx context.Context, e *domain.Export) error {
	s := e.Snapshot()
	err := r.db.WithTenantTx(ctx, s.TenantID, func(tx pgx.Tx) error {
		err := sqlcgen.New(tx).CreateExport(ctx, sqlcgen.CreateExportParams{
			TenantID: s.TenantID, ID: s.ID, RequestedBy: s.RequestedBy, Status: string(s.Status), RequestedAt: s.RequestedAt,
		})
		if err != nil {
			return err
		}
		return r.enqueue(ctx, tx, s.TenantID, s.ID)
	})
	switch {
	case db.Violates(err, db.UniqueViolation, onePendingIndex):
		return domain.ErrExportInProgress
	case err != nil:
		return fmt.Errorf("dataexport: create export: %w", err)
	}
	return nil
}

// Get returns an export of the tenant, or domain.ErrExportNotFound.
func (r *ExportRepository) Get(ctx context.Context, tenantID, exportID uuid.UUID) (*domain.Export, error) {
	row, err := db.Read(ctx, r.db, tenantID, func(tx pgx.Tx) (sqlcgen.DataExport, error) {
		return sqlcgen.New(tx).GetExport(ctx, sqlcgen.GetExportParams{TenantID: tenantID, ID: exportID})
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, domain.ErrExportNotFound
	case err != nil:
		return nil, fmt.Errorf("dataexport: get export: %w", err)
	}
	return exportFromRow(row)
}

// List returns the tenant's latest exports, newest first.
func (r *ExportRepository) List(ctx context.Context, tenantID uuid.UUID, limit int32) ([]*domain.Export, error) {
	rows, err := db.Read(ctx, r.db, tenantID, func(tx pgx.Tx) ([]sqlcgen.DataExport, error) {
		return sqlcgen.New(tx).ListExports(ctx, sqlcgen.ListExportsParams{TenantID: tenantID, MaxExports: limit})
	})
	if err != nil {
		return nil, fmt.Errorf("dataexport: list exports: %w", err)
	}
	out := make([]*domain.Export, 0, len(rows))
	for _, row := range rows {
		e, err := exportFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// Save stores an export's new state; domain.ErrExportNotFound if it does
// not exist.
func (r *ExportRepository) Save(ctx context.Context, e *domain.Export) error {
	s := e.Snapshot()
	affected, err := db.Affected(ctx, r.db, s.TenantID, func(tx pgx.Tx) (int64, error) {
		return sqlcgen.New(tx).UpdateExport(ctx, sqlcgen.UpdateExportParams{
			TenantID: s.TenantID, ID: s.ID, Status: string(s.Status), FinishedAt: optional(s.FinishedAt),
			ExpiresAt: optional(s.ExpiresAt), Size: s.Size, Failure: s.Failure,
		})
	})
	switch {
	case err != nil:
		return fmt.Errorf("dataexport: save export: %w", err)
	case affected == 0:
		return domain.ErrExportNotFound
	}
	return nil
}

// Expired finds, across tenants, the ready exports whose availability
// ended at now, through the SECURITY DEFINER function (outside any tenant).
func (r *ExportRepository) Expired(ctx context.Context, now time.Time, limit int32) ([]domain.ExportRef, error) {
	var out []domain.ExportRef
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		rows, err := sqlcgen.New(tx).ExpiredExports(ctx, sqlcgen.ExpiredExportsParams{Now: now, MaxExports: limit})
		for _, row := range rows {
			out = append(out, domain.ExportRef{TenantID: row.TenantID, ExportID: row.ExportID})
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("dataexport: find expired exports: %w", err)
	}
	return out, nil
}

func exportFromRow(row sqlcgen.DataExport) (*domain.Export, error) {
	e, err := domain.RestoreExport(domain.Snapshot{
		ID: row.ID, TenantID: row.TenantID, RequestedBy: row.RequestedBy, Status: domain.Status(row.Status),
		RequestedAt: row.RequestedAt, FinishedAt: value(row.FinishedAt), ExpiresAt: value(row.ExpiresAt),
		Size: row.Size, Failure: row.Failure,
	})
	if err != nil {
		return nil, fmt.Errorf("dataexport: export %s: %w", row.ID, err)
	}
	return e, nil
}

// optional stores the zero time as NULL.
func optional(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func value(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}
