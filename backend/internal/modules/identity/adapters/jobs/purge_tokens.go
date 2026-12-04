package jobs

import "github.com/riverqueue/river"

// PurgeTokensArgs are the arguments of the daily job that deletes the
// expired refresh tokens. It has no tenant: the use case finds them in
// every tenant and works each one within its own.
type PurgeTokensArgs struct{}

// Kind names the job in River.
func (PurgeTokensArgs) Kind() string { return "identity.purge_refresh_tokens" }

// PurgeTokensSchedule enqueues PurgeTokensArgs every night at 4:30 in
// Bogotá: after the demo reset (3:00) and the files' purge (4:00).
func PurgeTokensSchedule() *river.PeriodicJob { return daily(PurgeTokensArgs{}, 4, 30) }
