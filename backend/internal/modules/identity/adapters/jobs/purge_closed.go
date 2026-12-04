package jobs

import "github.com/riverqueue/river"

// PurgeClosedArgs are the arguments of the daily job that deletes the
// tenants whose closure's grace period ended. It has no tenant: the use
// case finds them across tenants.
type PurgeClosedArgs struct{}

// Kind names the job in River.
func (PurgeClosedArgs) Kind() string { return "identity.purge_closed_tenants" }

// PurgeClosedSchedule enqueues PurgeClosedArgs every night at 5:00 in
// Bogotá, after the other purges.
func PurgeClosedSchedule() *river.PeriodicJob { return daily(PurgeClosedArgs{}, 5, 0) }
