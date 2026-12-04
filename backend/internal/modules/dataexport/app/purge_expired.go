package app

import (
	"context"
	"errors"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/usecase"
)

// purgeBatch bounds the exports one run expires; the daily job drains a
// backlog over several nights.
const purgeBatch int32 = 500

// PurgeExpired deletes the ZIP of every ready export whose availability
// ended, in every tenant, and returns how many. Each export is read and
// checked within its tenant, and marked expired in the same transaction
// that deletes its parts.
func (s *Service) PurgeExpired(ctx context.Context) (_ int, err error) {
	ctx, span := s.spans.Start(ctx, "PurgeExpired")
	defer func() { usecase.End(span, err) }()

	now := s.Now()
	refs, err := s.Exports.Expired(ctx, now, purgeBatch)
	if err != nil {
		return 0, err
	}
	purged := 0
	for _, ref := range refs {
		err := s.Tx.InTx(ctx, ref.TenantID, func(ctx context.Context) error {
			export, err := s.exportOf(ctx, ref.TenantID, ref.ExportID)
			if err != nil {
				return err
			}
			if err := export.Expire(now); err != nil {
				return err
			}
			if err := s.Chunks.Clear(ctx, ref.TenantID, ref.ExportID); err != nil {
				return err
			}
			return s.Exports.Save(ctx, export)
		})
		switch {
		case errors.Is(err, domain.ErrExportNotExpired):
			continue
		case err != nil:
			return purged, err
		}
		purged++
		s.count(ctx, "expired")
	}
	span.SetAttributes(attribute.Int("dataexport.purged", purged))
	s.Logger.InfoContext(ctx, "expired data exports purged", slog.Int("exports", purged))
	return purged, nil
}
