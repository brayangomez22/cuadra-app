// Package jobs holds the identity module's background jobs: the nightly
// purge of expired refresh tokens and the deletion of the closed tenants.
// Both are daily purges across tenants, worked by DailyPurge.
package jobs

import (
	"context"

	"github.com/riverqueue/river"

	"github.com/brayangomez22/cuadra-app/backend/internal/platform/jobs"
)

// DailyPurge works the daily job with arguments A by running Purge, a use
// case that finds what to delete in every tenant and works each one within
// its own. An error makes River retry the job; what was already deleted is
// not found again.
type DailyPurge[A river.JobArgs] struct {
	river.WorkerDefaults[A]
	Purge func(ctx context.Context) (int, error)
}

// Work runs the purge.
func (w *DailyPurge[A]) Work(ctx context.Context, _ *river.Job[A]) error {
	_, err := w.Purge(ctx)
	return err
}

// daily is the periodic job that enqueues args every night at hour:minute
// in Bogotá, with its kind as its ID.
func daily(args river.JobArgs, hour, minute int) *river.PeriodicJob {
	return river.NewPeriodicJob(jobs.Daily(hour, minute, jobs.Bogota),
		func() (river.JobArgs, *river.InsertOpts) { return args, nil },
		&river.PeriodicJobOpts{ID: args.Kind()})
}
