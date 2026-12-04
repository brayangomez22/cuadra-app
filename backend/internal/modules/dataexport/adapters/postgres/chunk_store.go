package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/adapters/postgres/sqlcgen"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/db"
)

// ChunkStore implements domain.ChunkStore on PostgreSQL (bytea parts).
type ChunkStore struct{ db *db.DB }

// NewChunkStore returns a ChunkStore on d.
func NewChunkStore(d *db.DB) *ChunkStore { return &ChunkStore{db: d} }

// Clear deletes the parts of an export.
func (s *ChunkStore) Clear(ctx context.Context, tenantID, exportID uuid.UUID) error {
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return sqlcgen.New(tx).DeleteChunks(ctx, sqlcgen.DeleteChunksParams{TenantID: tenantID, ExportID: exportID})
	})
	if err != nil {
		return fmt.Errorf("dataexport: clear parts: %w", err)
	}
	return nil
}

// Append stores part seq of an export, in its own transaction.
func (s *ChunkStore) Append(ctx context.Context, tenantID, exportID uuid.UUID, seq int32, data []byte) error {
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return sqlcgen.New(tx).InsertChunk(ctx, sqlcgen.InsertChunkParams{
			TenantID: tenantID, ExportID: exportID, Seq: seq, Content: data,
		})
	})
	if err != nil {
		return fmt.Errorf("dataexport: store part %d: %w", seq, err)
	}
	return nil
}

// Each calls fn with the parts of an export in order, reading each one in
// its own transaction so a download holds neither a connection nor more
// than one part at a time.
func (s *ChunkStore) Each(ctx context.Context, tenantID, exportID uuid.UUID, fn func([]byte) error) error {
	for seq := int32(0); ; seq++ {
		part, err := db.Read(ctx, s.db, tenantID, func(tx pgx.Tx) ([]byte, error) {
			return sqlcgen.New(tx).GetChunk(ctx, sqlcgen.GetChunkParams{TenantID: tenantID, ExportID: exportID, Seq: seq})
		})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil
		case err != nil:
			return fmt.Errorf("dataexport: read part %d: %w", seq, err)
		}
		if err := fn(part); err != nil {
			return err
		}
	}
}
