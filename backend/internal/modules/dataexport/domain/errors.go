package domain

import "errors"

// Errors of the data export.
var (
	// ErrMissingIDs: an export without its tenant or who requested it.
	ErrMissingIDs = errors.New("dataexport: an export needs its tenant and who requested it")
	// ErrInvalidStatus: a stored export with an unknown status.
	ErrInvalidStatus = errors.New("dataexport: invalid export status")
	// ErrExportNotFound: no export with that ID in the tenant.
	ErrExportNotFound = errors.New("dataexport: export not found")
	// ErrExportInProgress: the tenant already has an export being generated.
	ErrExportInProgress = errors.New("dataexport: an export is already in progress")
	// ErrExportFinished: the export already completed or failed.
	ErrExportFinished = errors.New("dataexport: the export already finished")
	// ErrEmptyExport: a completed export must have content.
	ErrEmptyExport = errors.New("dataexport: an export cannot be empty")
	// ErrExportNotReady: the export is still being generated, or failed.
	ErrExportNotReady = errors.New("dataexport: the export is not ready")
	// ErrExportExpired: the export is past its availability.
	ErrExportExpired = errors.New("dataexport: the export expired")
	// ErrExportNotExpired: the export cannot be expired yet.
	ErrExportNotExpired = errors.New("dataexport: the export has not expired")
	// ErrWeakLinkKey: the link key is shorter than 32 bytes.
	ErrWeakLinkKey = errors.New("dataexport: the link key must have at least 32 bytes")
	// ErrInvalidLink: a download link that was altered or not signed by us.
	ErrInvalidLink = errors.New("dataexport: invalid download link")
	// ErrLinkExpired: a download link past its validity.
	ErrLinkExpired = errors.New("dataexport: the download link expired")
)
