package app_test

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
)

// fakeExports stores exports in memory, by tenant; queued are the exports
// whose job was queued.
type fakeExports struct {
	mu     sync.Mutex
	stored map[uuid.UUID][]domain.Snapshot
	queued []uuid.UUID
}

func newFakeExports() *fakeExports { return &fakeExports{stored: map[uuid.UUID][]domain.Snapshot{}} }

func (f *fakeExports) Create(_ context.Context, e *domain.Export) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.stored[e.TenantID()] {
		if s.Status == domain.StatusPending {
			return domain.ErrExportInProgress
		}
	}
	f.stored[e.TenantID()] = append(f.stored[e.TenantID()], e.Snapshot())
	f.queued = append(f.queued, e.ID())
	return nil
}

func (f *fakeExports) Get(_ context.Context, tenantID, exportID uuid.UUID) (*domain.Export, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.stored[tenantID] {
		if s.ID == exportID {
			return domain.RestoreExport(s)
		}
	}
	return nil, domain.ErrExportNotFound
}

func (f *fakeExports) List(_ context.Context, tenantID uuid.UUID, limit int32) ([]*domain.Export, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*domain.Export
	for _, s := range slices.Backward(f.stored[tenantID]) {
		if len(out) == int(limit) {
			break
		}
		e, err := domain.RestoreExport(s)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func (f *fakeExports) Save(_ context.Context, e *domain.Export) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, s := range f.stored[e.TenantID()] {
		if s.ID == e.ID() {
			f.stored[e.TenantID()][i] = e.Snapshot()
			return nil
		}
	}
	return domain.ErrExportNotFound
}

func (f *fakeExports) Expired(_ context.Context, now time.Time, limit int32) ([]domain.ExportRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.ExportRef
	for tenantID, all := range f.stored {
		for _, s := range all {
			if s.Status == domain.StatusReady && !now.Before(s.ExpiresAt) && len(out) < int(limit) {
				out = append(out, domain.ExportRef{TenantID: tenantID, ExportID: s.ID})
			}
		}
	}
	return out, nil
}

// fakeChunks stores the parts of each export in memory.
type fakeChunks struct {
	mu    sync.Mutex
	parts map[uuid.UUID][][]byte
}

func newFakeChunks() *fakeChunks { return &fakeChunks{parts: map[uuid.UUID][][]byte{}} }

func (f *fakeChunks) Clear(_ context.Context, _, exportID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.parts, exportID)
	return nil
}

func (f *fakeChunks) Append(_ context.Context, _, exportID uuid.UUID, seq int32, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if int(seq) != len(f.parts[exportID]) {
		panic("parts appended out of order")
	}
	f.parts[exportID] = append(f.parts[exportID], slices.Clone(data))
	return nil
}

func (f *fakeChunks) Each(_ context.Context, _, exportID uuid.UUID, fn func([]byte) error) error {
	f.mu.Lock()
	parts := slices.Clone(f.parts[exportID])
	f.mu.Unlock()
	for _, p := range parts {
		if err := fn(p); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeChunks) count(exportID uuid.UUID) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.parts[exportID])
}

// fakeTx runs fn without a transaction: the fakes keep no state to undo.
type fakeTx struct{}

func (fakeTx) InTx(ctx context.Context, _ uuid.UUID, fn func(context.Context) error) error {
	return fn(ctx)
}
