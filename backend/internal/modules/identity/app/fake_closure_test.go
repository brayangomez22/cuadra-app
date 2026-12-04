package app_test

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/identity/domain"
)

// fakeClosures finds and deletes the closed tenants of fakeTenants, like
// the SECURITY DEFINER functions: purged are the tenants deleted.
type fakeClosures struct {
	tenants *fakeTenants
	users   *fakeUsers
	purged  []uuid.UUID
}

func (f *fakeClosures) DueClosures(_ context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	f.tenants.mu.Lock()
	defer f.tenants.mu.Unlock()
	var out []uuid.UUID
	for id, t := range f.tenants.byID {
		if c, ok := t.Closure(); ok && !now.Before(c.PurgeAfter) {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return out[:min(limit, len(out))], nil
}

func (f *fakeClosures) PurgeClosed(ctx context.Context, id uuid.UUID, now time.Time) error {
	t, err := f.tenants.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if !t.PurgeDue(now) {
		return domain.ErrNotClosing
	}
	f.tenants.remove(id)
	f.users.mu.Lock()
	for uid, u := range f.users.byID {
		if u.TenantID() == id {
			delete(f.users.byID, uid)
		}
	}
	f.users.mu.Unlock()
	f.purged = append(f.purged, id)
	return nil
}
