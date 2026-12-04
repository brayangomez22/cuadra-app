// Package jobs runs the data export module's background jobs on River: the
// generation of an export's ZIP and the daily deletion of the expired
// ones. It is an adapter like HTTP: it receives the job and calls a use
// case.
package jobs

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/brayangomez22/cuadra-app/backend/internal/platform/jobs"
)

// runTimeout is how long one attempt may take: a large tenant with its
// electronic documents takes minutes. An attempt cut short starts over.
const runTimeout = 30 * time.Minute

// maxAttempts are the tries of one export: on the last one a failure marks
// the export failed, so the owner can ask for another.
const maxAttempts = 3

// RunExportArgs are the arguments of the job that generates an export. The
// tenant travels here because the job has no request; the API set it from
// the owner's token when the export was requested.
type RunExportArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	ExportID uuid.UUID `json:"export_id"`
}

// Kind names the job in River.
func (RunExportArgs) Kind() string { return "dataexport.run" }

// InsertOpts makes the job unique per export and bounds its attempts.
func (RunExportArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: maxAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// Runner is the use case the job runs (*app.Service).
type Runner interface {
	RunExport(ctx context.Context, tenantID, exportID uuid.UUID, lastAttempt bool) error
}

// RunExportWorker works the RunExportArgs jobs.
type RunExportWorker struct {
	river.WorkerDefaults[RunExportArgs]
	Runner Runner
}

// Work generates the export. An error makes River retry the job later.
func (w *RunExportWorker) Work(ctx context.Context, job *river.Job[RunExportArgs]) error {
	return w.Runner.RunExport(ctx, job.Args.TenantID, job.Args.ExportID, job.Attempt >= job.MaxAttempts)
}

// Timeout is the most one attempt may take.
func (w *RunExportWorker) Timeout(*river.Job[RunExportArgs]) time.Duration { return runTimeout }

// Enqueuer returns the function the repository enqueues a requested export
// with, in the transaction that stores it.
func Enqueuer(c *jobs.Client) func(ctx context.Context, tx pgx.Tx, tenantID, exportID uuid.UUID) error {
	return func(ctx context.Context, tx pgx.Tx, tenantID, exportID uuid.UUID) error {
		_, err := c.InsertTx(ctx, tx, RunExportArgs{TenantID: tenantID, ExportID: exportID}, nil)
		return err
	}
}
