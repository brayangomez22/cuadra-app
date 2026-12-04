package app

import (
	"context"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/usecase"
)

// listLimit bounds the exports listed: they expire in a week, so a few
// cover any real use.
const listLimit int32 = 20

// RequestExport asks for an export of all the actor's tenant data, which a
// background job generates. domain.ErrExportInProgress if one is already
// being generated.
func (s *Service) RequestExport(ctx context.Context, a Actor) (_ *domain.Export, err error) {
	ctx, span := s.startSpan(ctx, "RequestExport", a)
	defer func() { usecase.End(span, err) }()

	export, err := domain.NewExport(a.TenantID, a.UserID, s.Now())
	if err != nil {
		return nil, err
	}
	span.SetAttributes(attribute.String("export.id", export.ID().String()))
	if err := s.Exports.Create(ctx, export); err != nil {
		return nil, err
	}
	s.count(ctx, "requested")
	return export, nil
}

// ListExports returns the actor's tenant latest exports, newest first.
func (s *Service) ListExports(ctx context.Context, a Actor) (_ []*domain.Export, err error) {
	ctx, span := s.startSpan(ctx, "ListExports", a)
	defer func() { usecase.End(span, err) }()
	return s.Exports.List(ctx, a.TenantID, listLimit)
}

// exportOf returns an export of the actor's tenant.
func (s *Service) exportOf(ctx context.Context, tenantID, exportID uuid.UUID) (*domain.Export, error) {
	return s.Exports.Get(ctx, tenantID, exportID)
}
