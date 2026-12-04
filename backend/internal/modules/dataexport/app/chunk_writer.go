package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
)

// chunkWriter stores what is written to it in parts of size bytes, so a
// ZIP of any size is never held whole in memory.
type chunkWriter struct {
	ctx                context.Context // a writer's calls carry no context
	store              domain.ChunkStore
	tenantID, exportID uuid.UUID
	buf                []byte
	size               int
	seq                int32
	written            int64
}

func newChunkWriter(ctx context.Context, store domain.ChunkStore, tenantID, exportID uuid.UUID, size int) *chunkWriter {
	return &chunkWriter{ctx: ctx, store: store, tenantID: tenantID, exportID: exportID, size: size, buf: make([]byte, 0, size)}
}

// Write buffers p, storing each part as it fills.
func (w *chunkWriter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		take := min(w.size-len(w.buf), len(p))
		w.buf = append(w.buf, p[:take]...)
		p = p[take:]
		if len(w.buf) == w.size {
			if err := w.Flush(); err != nil {
				return n - len(p), err
			}
		}
	}
	return n, nil
}

// Flush stores what is buffered as the next part.
func (w *chunkWriter) Flush() error {
	if len(w.buf) == 0 {
		return nil
	}
	if err := w.store.Append(w.ctx, w.tenantID, w.exportID, w.seq, w.buf); err != nil {
		return err
	}
	w.written += int64(len(w.buf))
	w.seq++
	w.buf = w.buf[:0]
	return nil
}

// Written is how many bytes were stored.
func (w *chunkWriter) Written() int64 { return w.written }
