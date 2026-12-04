// Package app holds the data export's use cases: the owner asks for an
// export, a background job generates its ZIP, the owner downloads it with
// a signed link, and a daily job deletes the expired ones.
package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/usecase"
)

const instrumentationName = "github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport"

// defaultChunkSize is the size of each stored part of a ZIP: big enough
// that a large export is a few hundred rows, small enough to hold in
// memory while it is written or sent.
const defaultChunkSize = 8 << 20

// Actor is who runs a use case: ids from the access token.
type Actor struct {
	TenantID uuid.UUID
	UserID   uuid.UUID
}

// Transactor runs fn in one transaction of tenantID; the repositories
// called with the context it passes join it.
type Transactor interface {
	InTx(ctx context.Context, tenantID uuid.UUID, fn func(context.Context) error) error
}

// Deps are the Service's dependencies. LinkKey signs the download links
// (32 bytes or more); ChunkSize defaults to 8 MiB, Now to time.Now, the
// providers to no-ops and Logger to a discarding logger.
type Deps struct {
	Exports        domain.ExportRepository
	Chunks         domain.ChunkStore
	Source         domain.Source
	Tx             Transactor
	LinkKey        []byte
	ChunkSize      int
	Now            func() time.Time
	TracerProvider trace.TracerProvider
	MeterProvider  metric.MeterProvider
	Logger         *slog.Logger
}

// Service runs the data export's use cases.
type Service struct {
	Deps
	links     domain.LinkSigner
	spans     usecase.Spans
	exports   metric.Int64Counter
	downloads metric.Int64Counter
	unknown   metric.Int64Counter
	size      metric.Float64Histogram
	duration  metric.Float64Histogram
}

// NewService builds a Service. It fails if a dependency is missing, the
// link key is too short or a metric instrument cannot be created.
func NewService(d Deps) (*Service, error) {
	if usecase.AnyNil(d.Exports, d.Chunks, d.Source, d.Tx) {
		return nil, errors.New("dataexport: missing service dependency")
	}
	links, err := domain.NewLinkSigner(d.LinkKey)
	if err != nil {
		return nil, err
	}
	if d.ChunkSize <= 0 {
		d.ChunkSize = defaultChunkSize
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	d.Logger = usecase.Logger(d.Logger)
	s := &Service{Deps: d, links: links, spans: usecase.NewSpans(d.TracerProvider, instrumentationName, "dataexport")}
	err = usecase.Create(usecase.Meter(d.MeterProvider, instrumentationName),
		usecase.Counter(&s.exports, "cuadra.dataexport.exports",
			"Data exports by what happened to them: requested, ready, failed or expired.", "{export}"),
		usecase.Counter(&s.downloads, "cuadra.dataexport.downloads",
			"Data exports downloaded.", "{download}"),
		usecase.Counter(&s.unknown, "cuadra.dataexport.unclassified_tables",
			"Tables left out of an export because nobody classified them, by table.", "{table}"),
		usecase.Histogram(&s.size, "cuadra.dataexport.size",
			"Size of the generated ZIP.", "By", 1<<20, 10<<20, 100<<20, 500<<20, 1<<30, 5<<30),
		usecase.Histogram(&s.duration, "cuadra.dataexport.duration",
			"Time to generate an export.", "s", 1, 5, 15, 60, 300, 900, 1800),
	)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// startSpan opens the use case's span with the actor's tenant and user.
func (s *Service) startSpan(ctx context.Context, name string, a Actor) (context.Context, trace.Span) {
	return s.spans.StartFor(ctx, name, a.TenantID, a.UserID)
}

// count adds an export to cuadra.dataexport.exports with what happened.
func (s *Service) count(ctx context.Context, status string) {
	s.exports.Add(ctx, 1, metric.WithAttributes(attribute.String("status", status)))
}
