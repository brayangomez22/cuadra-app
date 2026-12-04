package domain

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"
)

// ExportRepository stores the exports of each tenant.
type ExportRepository interface {
	// Create stores a pending export and queues the job that generates it,
	// in one transaction. ErrExportInProgress if the tenant has another
	// pending export.
	Create(ctx context.Context, e *Export) error
	// Get returns an export of the tenant, or ErrExportNotFound.
	Get(ctx context.Context, tenantID, exportID uuid.UUID) (*Export, error)
	// List returns the tenant's latest exports, newest first.
	List(ctx context.Context, tenantID uuid.UUID, limit int32) ([]*Export, error)
	// Save stores an export's new state.
	Save(ctx context.Context, e *Export) error
	// Expired finds, in every tenant, up to limit ready exports whose
	// availability ended at now.
	Expired(ctx context.Context, now time.Time, limit int32) ([]ExportRef, error)
}

// ExportRef identifies an export across tenants.
type ExportRef struct {
	TenantID, ExportID uuid.UUID
}

// ChunkStore stores an export's ZIP in consecutive parts: a ZIP with the
// electronic documents can outgrow what one value holds.
type ChunkStore interface {
	// Clear deletes the parts of an export.
	Clear(ctx context.Context, tenantID, exportID uuid.UUID) error
	// Append stores part seq (from 0) of an export.
	Append(ctx context.Context, tenantID, exportID uuid.UUID, seq int32, data []byte) error
	// Each calls fn with the parts of an export, in order, reading one at a
	// time.
	Each(ctx context.Context, tenantID, exportID uuid.UUID, fn func([]byte) error) error
}

// Source reads a tenant's data for an export.
type Source interface {
	// Snapshot calls fn with the tenant's data as of one instant, so every
	// table of the export agrees with the others.
	Snapshot(ctx context.Context, tenantID uuid.UUID, fn func(context.Context, TenantData) error) error
}

// TenantData is the tenant's data as of one instant.
type TenantData interface {
	// Tables lists the tables with the tenant's data, and the tenants
	// table, with their columns.
	Tables(ctx context.Context) ([]Table, error)
	// CopyCSV writes the tenant's rows of a table as CSV with a header.
	CopyCSV(ctx context.Context, dump TableDump, w io.Writer) error
	// EachDocumentFile calls fn with each electronic document's file.
	EachDocumentFile(ctx context.Context, fn func(documentID uuid.UUID, kind string, content []byte) error) error
}
