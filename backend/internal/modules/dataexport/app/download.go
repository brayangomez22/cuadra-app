package app

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/usecase"
)

// DownloadLink is a signed link to download an export, until ExpiresAt.
type DownloadLink struct {
	Token     string
	ExpiresAt time.Time
}

// Download is an export ready to be sent: its file name and size, and
// WriteTo, which sends its parts.
type Download struct {
	FileName string
	Size     int64
	store    domain.ChunkStore
	export   *domain.Export
}

// CreateDownloadLink signs a link to download an export of the actor's
// tenant, valid for domain.LinkLifetime: domain.ErrExportNotReady or
// domain.ErrExportExpired if it cannot be downloaded.
func (s *Service) CreateDownloadLink(ctx context.Context, a Actor, exportID uuid.UUID) (_ DownloadLink, err error) {
	ctx, span := s.startSpan(ctx, "CreateDownloadLink", a)
	defer func() { usecase.End(span, err) }()
	span.SetAttributes(attribute.String("export.id", exportID.String()))

	export, err := s.exportOf(ctx, a.TenantID, exportID)
	if err != nil {
		return DownloadLink{}, err
	}
	now := s.Now()
	if err := export.Downloadable(now); err != nil {
		return DownloadLink{}, err
	}
	token, expiresAt := s.links.Sign(a.TenantID, exportID, now)
	return DownloadLink{Token: token, ExpiresAt: expiresAt}, nil
}

// OpenDownload checks a download link and returns its export, ready to be
// sent: domain.ErrInvalidLink or domain.ErrLinkExpired for a bad link,
// and the export's own errors if it can no longer be downloaded.
func (s *Service) OpenDownload(ctx context.Context, token string) (_ Download, err error) {
	ctx, span := s.spans.Start(ctx, "OpenDownload")
	defer func() { usecase.End(span, err) }()

	now := s.Now()
	link, err := s.links.Verify(token, now)
	if err != nil {
		return Download{}, err
	}
	span.SetAttributes(attribute.String("tenant.id", link.TenantID.String()), attribute.String("export.id", link.ExportID.String()))
	export, err := s.exportOf(ctx, link.TenantID, link.ExportID)
	if err != nil {
		return Download{}, err
	}
	if err := export.Downloadable(now); err != nil {
		return Download{}, err
	}
	s.downloads.Add(ctx, 1)
	return Download{
		FileName: "cuadra-datos-" + export.RequestedAt().In(domain.Bogota).Format("2006-01-02") + ".zip",
		Size:     export.Size(), store: s.Chunks, export: export,
	}, nil
}

// Name is the ZIP's file name.
func (d Download) Name() string { return d.FileName }

// Len is the ZIP's size in bytes.
func (d Download) Len() int64 { return d.Size }

// WriteTo sends the export's ZIP to w, one part at a time.
func (d Download) WriteTo(ctx context.Context, w io.Writer) error {
	return d.store.Each(ctx, d.export.TenantID(), d.export.ID(), func(part []byte) error {
		_, err := w.Write(part)
		return err
	})
}
