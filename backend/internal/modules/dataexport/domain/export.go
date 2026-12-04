package domain

import (
	"time"

	"github.com/google/uuid"
)

// Status is where an export is in its lifecycle.
type Status string

// Export statuses: pending while it is generated, then ready to download
// (until it expires) or failed with its reason.
const (
	StatusPending Status = "pending"
	StatusReady   Status = "ready"
	StatusFailed  Status = "failed"
	StatusExpired Status = "expired"
)

func (s Status) valid() bool {
	switch s {
	case StatusPending, StatusReady, StatusFailed, StatusExpired:
		return true
	}
	return false
}

// ExportLifetime is how long a ready export can be downloaded. Afterwards
// its file is deleted: a copy of all the data should not live forever.
const ExportLifetime = 7 * 24 * time.Hour

// Export is an owner's request for a copy of all the tenant's data, which
// a background job generates as a ZIP.
type Export struct {
	s Snapshot
}

// Snapshot is an export's stored state.
type Snapshot struct {
	ID, TenantID, RequestedBy uuid.UUID
	Status                    Status
	RequestedAt               time.Time
	// FinishedAt is when it became ready or failed; ExpiresAt, when a
	// ready export stops being downloadable.
	FinishedAt, ExpiresAt time.Time
	// Size is the ZIP's size in bytes.
	Size    int64
	Failure string
}

// NewExport starts a pending export of tenantID, requested by requestedBy.
func NewExport(tenantID, requestedBy uuid.UUID, at time.Time) (*Export, error) {
	if tenantID == uuid.Nil || requestedBy == uuid.Nil {
		return nil, ErrMissingIDs
	}
	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	return &Export{s: Snapshot{
		ID: id, TenantID: tenantID, RequestedBy: requestedBy, Status: StatusPending, RequestedAt: at.UTC(),
	}}, nil
}

// RestoreExport rebuilds a stored export.
func RestoreExport(s Snapshot) (*Export, error) {
	if s.ID == uuid.Nil || s.TenantID == uuid.Nil || s.RequestedBy == uuid.Nil {
		return nil, ErrMissingIDs
	}
	if !s.Status.valid() {
		return nil, ErrInvalidStatus
	}
	return &Export{s: s}, nil
}

// ID is the export's ID.
func (e *Export) ID() uuid.UUID { return e.s.ID }

// TenantID is the tenant whose data it carries.
func (e *Export) TenantID() uuid.UUID { return e.s.TenantID }

// RequestedBy is the user who asked for it.
func (e *Export) RequestedBy() uuid.UUID { return e.s.RequestedBy }

// Status is where it is in its lifecycle.
func (e *Export) Status() Status { return e.s.Status }

// IsPending reports whether it is still being generated.
func (e *Export) IsPending() bool { return e.s.Status == StatusPending }

// RequestedAt is when it was requested.
func (e *Export) RequestedAt() time.Time { return e.s.RequestedAt }

// ExpiresAt is when a ready export stops being downloadable.
func (e *Export) ExpiresAt() time.Time { return e.s.ExpiresAt }

// Size is the ZIP's size in bytes.
func (e *Export) Size() int64 { return e.s.Size }

// Failure is why a failed export failed.
func (e *Export) Failure() string { return e.s.Failure }

// Snapshot returns its stored state.
func (e *Export) Snapshot() Snapshot { return e.s }

// Complete marks a pending export ready with its ZIP of size bytes,
// downloadable for ExportLifetime.
func (e *Export) Complete(size int64, at time.Time) error {
	if !e.IsPending() {
		return ErrExportFinished
	}
	if size <= 0 {
		return ErrEmptyExport
	}
	at = at.UTC()
	e.s.Status, e.s.Size, e.s.FinishedAt, e.s.ExpiresAt = StatusReady, size, at, at.Add(ExportLifetime)
	return nil
}

// Fail marks a pending export failed with its reason; the owner can ask
// for another one.
func (e *Export) Fail(reason string, at time.Time) error {
	if !e.IsPending() {
		return ErrExportFinished
	}
	e.s.Status, e.s.Failure, e.s.FinishedAt = StatusFailed, reason, at.UTC()
	return nil
}

// Downloadable returns nil if the export can be downloaded at now:
// ErrExportNotReady while it is generated or if it failed, and
// ErrExportExpired past its ExpiresAt.
func (e *Export) Downloadable(now time.Time) error {
	switch {
	case e.s.Status == StatusExpired:
		return ErrExportExpired
	case e.s.Status != StatusReady:
		return ErrExportNotReady
	case !now.Before(e.s.ExpiresAt):
		return ErrExportExpired
	}
	return nil
}

// Expire marks a ready export whose availability ended at now as expired,
// so its file can be deleted (ErrExportNotExpired otherwise).
func (e *Export) Expire(now time.Time) error {
	if e.s.Status != StatusReady || now.Before(e.s.ExpiresAt) {
		return ErrExportNotExpired
	}
	e.s.Status = StatusExpired
	return nil
}
