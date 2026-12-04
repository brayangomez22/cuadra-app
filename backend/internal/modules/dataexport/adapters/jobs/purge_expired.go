package jobs

import (
	"context"

	"github.com/riverqueue/river"

	"github.com/brayangomez22/cuadra-app/backend/internal/platform/jobs"
)

// purgeHour and purgeMinute are when the expired exports are deleted each
// night, in Bogotá: with the other nightly purges.
const (
	purgeHour   = 4
	purgeMinute = 15
)

// PurgeExpiredArgs are the arguments of the daily job that deletes the ZIP
// of the expired exports. It has no tenant: the use case finds them across
// tenants and works each one within its own.
type PurgeExpiredArgs struct{}

// Kind names the job in River.
func (PurgeExpiredArgs) Kind() string { return "dataexport.purge_expired" }

// Purger is the use case the job runs (*app.Service).
type Purger interface {
	PurgeExpired(ctx context.Context) (int, error)
}

// PurgeExpiredWorker works the PurgeExpiredArgs jobs.
type PurgeExpiredWorker struct {
	river.WorkerDefaults[PurgeExpiredArgs]
	Purger Purger
}

// Work deletes the expired exports' files. An error makes River retry the
// job; the exports already expired are not found again.
func (w *PurgeExpiredWorker) Work(ctx context.Context, _ *river.Job[PurgeExpiredArgs]) error {
	_, err := w.Purger.PurgeExpired(ctx)
	return err
}

// PurgeExpiredSchedule is the periodic job that enqueues PurgeExpiredArgs
// every night in Bogotá.
func PurgeExpiredSchedule() *river.PeriodicJob {
	return river.NewPeriodicJob(jobs.Daily(purgeHour, purgeMinute, jobs.Bogota),
		func() (river.JobArgs, *river.InsertOpts) { return PurgeExpiredArgs{}, nil },
		&river.PeriodicJobOpts{ID: PurgeExpiredArgs{}.Kind()})
}
