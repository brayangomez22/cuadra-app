// Package httpadapter exposes the data export over HTTP: it implements the
// strict server generated from the "data-export" operations of
// api/openapi.yaml (dataexportapi) and only translates HTTP ↔ use case.
package httpadapter

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/adapters/http/dataexportapi"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/app"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/auth"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/httpx"
)

// downloadPath is where a signed link downloads its export.
const downloadPath = "/api/v1/data-exports/download"

// errorRules maps the data export's domain errors to HTTP.
var errorRules = []httpx.ErrorRule{
	{Err: domain.ErrExportNotFound, Status: http.StatusNotFound, Code: "export_not_found", Message: "La exportación no existe."},
	{Err: domain.ErrExportInProgress, Status: http.StatusConflict, Code: "export_in_progress",
		Message: "Ya se está generando una exportación de sus datos. Espere a que termine."},
	{Err: domain.ErrExportNotReady, Status: http.StatusConflict, Code: "export_not_ready",
		Message: "La exportación todavía no está lista o no se pudo generar."},
	{Err: domain.ErrExportExpired, Status: http.StatusGone, Code: "export_expired",
		Message: "La exportación venció. Pida una nueva."},
	{Err: domain.ErrInvalidLink, Status: http.StatusNotFound, Code: "invalid_link", Message: "El enlace de descarga no es válido."},
	{Err: domain.ErrLinkExpired, Status: http.StatusGone, Code: "link_expired",
		Message: "El enlace de descarga venció. Pida otro desde Cuadra."},
}

// Download is an export ready to be sent.
type Download interface {
	Name() string
	Len() int64
	WriteTo(ctx context.Context, w io.Writer) error
}

// UseCases are the data export use cases the handlers call.
type UseCases interface {
	RequestExport(ctx context.Context, a app.Actor) (*domain.Export, error)
	ListExports(ctx context.Context, a app.Actor) ([]*domain.Export, error)
	CreateDownloadLink(ctx context.Context, a app.Actor, exportID uuid.UUID) (app.DownloadLink, error)
	Download(ctx context.Context, token string) (Download, error)
}

// Handler implements dataexportapi.StrictServerInterface.
type Handler struct {
	uc  UseCases
	log *slog.Logger
}

var _ dataexportapi.StrictServerInterface = (*Handler)(nil)

// Register mounts the data export operations on mux, with their error
// mapping. Every operation but the download needs a principal.
func Register(mux *http.ServeMux, uc UseCases, log *slog.Logger) {
	errs := httpx.NewErrorMapper(log, errorRules...)
	dataexportapi.HandlerWithOptions(
		dataexportapi.NewStrictHandlerWithOptions(&Handler{uc: uc, log: log}, []dataexportapi.StrictMiddlewareFunc{requirePrincipal}, dataexportapi.StrictHTTPServerOptions{
			RequestErrorHandlerFunc:  errs.RequestError,
			ResponseErrorHandlerFunc: errs.ResponseError,
		}),
		dataexportapi.StdHTTPServerOptions{BaseRouter: mux, ErrorHandlerFunc: errs.RequestError},
	)
}

// requirePrincipal demands a principal, except to download with a link.
func requirePrincipal(next dataexportapi.StrictHandlerFunc, operationID string) dataexportapi.StrictHandlerFunc {
	if operationID == "DownloadDataExport" {
		return next
	}
	return auth.RequirePrincipal(next, operationID)
}

// actor is the token's user.
func actor(ctx context.Context) app.Actor {
	p, _ := auth.PrincipalFrom(ctx)
	return app.Actor{TenantID: p.TenantID, UserID: p.UserID}
}

// RequestDataExport asks for an export of the token's tenant.
func (h *Handler) RequestDataExport(ctx context.Context, _ dataexportapi.RequestDataExportRequestObject) (dataexportapi.RequestDataExportResponseObject, error) {
	e, err := h.uc.RequestExport(ctx, actor(ctx))
	if err != nil {
		return nil, err
	}
	return dataexportapi.RequestDataExport202JSONResponse(exportBody(e)), nil
}

// ListDataExports lists the token's tenant's exports.
func (h *Handler) ListDataExports(ctx context.Context, _ dataexportapi.ListDataExportsRequestObject) (dataexportapi.ListDataExportsResponseObject, error) {
	exports, err := h.uc.ListExports(ctx, actor(ctx))
	if err != nil {
		return nil, err
	}
	items := make([]dataexportapi.DataExport, 0, len(exports))
	for _, e := range exports {
		items = append(items, exportBody(e))
	}
	return dataexportapi.ListDataExports200JSONResponse{Items: items}, nil
}

// CreateDataExportLink signs a link to download an export.
func (h *Handler) CreateDataExportLink(ctx context.Context, req dataexportapi.CreateDataExportLinkRequestObject) (dataexportapi.CreateDataExportLinkResponseObject, error) {
	link, err := h.uc.CreateDownloadLink(ctx, actor(ctx), req.ExportId)
	if err != nil {
		return nil, err
	}
	return dataexportapi.CreateDataExportLink200JSONResponse{
		Url: downloadPath + "?token=" + url.QueryEscape(link.Token), ExpiresAt: link.ExpiresAt,
	}, nil
}

// DownloadDataExport streams an export's ZIP through a pipe: its parts are
// read one at a time while they are sent. A failure halfway closes the
// pipe with the error, which cuts the response short.
func (h *Handler) DownloadDataExport(ctx context.Context, req dataexportapi.DownloadDataExportRequestObject) (dataexportapi.DownloadDataExportResponseObject, error) {
	d, err := h.uc.Download(ctx, req.Params.Token)
	if err != nil {
		return nil, err
	}
	r, w := io.Pipe()
	go func() {
		err := d.WriteTo(ctx, w)
		if err != nil {
			h.log.ErrorContext(ctx, "data export download failed", slog.Any("error", err))
		}
		w.CloseWithError(err)
	}()
	disposition := `attachment; filename="` + d.Name() + `"`
	return dataexportapi.DownloadDataExport200ApplicationzipResponse{
		Body: r, ContentLength: d.Len(), Headers: dataexportapi.DownloadDataExport200ResponseHeaders{ContentDisposition: &disposition},
	}, nil
}

func exportBody(e *domain.Export) dataexportapi.DataExport {
	body := dataexportapi.DataExport{Id: e.ID(), Status: dataexportapi.DataExportStatus(e.Status()), RequestedAt: e.RequestedAt()}
	if !e.ExpiresAt().IsZero() {
		expiresAt, size := e.ExpiresAt(), e.Size()
		body.ExpiresAt, body.Size = &expiresAt, &size
	}
	return body
}
