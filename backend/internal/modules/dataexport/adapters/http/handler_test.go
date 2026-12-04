package httpadapter_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	httpadapter "github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/adapters/http"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/app"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/auth"
)

var now = time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC)

// stub answers the use cases with what each test sets.
type stub struct {
	request func(app.Actor) (*domain.Export, error)
	list    func(app.Actor) ([]*domain.Export, error)
	link    func(app.Actor, uuid.UUID) (app.DownloadLink, error)
	open    func(token string) (httpadapter.Download, error)
}

func (s *stub) RequestExport(_ context.Context, a app.Actor) (*domain.Export, error) {
	return s.request(a)
}
func (s *stub) ListExports(_ context.Context, a app.Actor) ([]*domain.Export, error) {
	return s.list(a)
}
func (s *stub) CreateDownloadLink(_ context.Context, a app.Actor, id uuid.UUID) (app.DownloadLink, error) {
	return s.link(a, id)
}
func (s *stub) Download(_ context.Context, token string) (httpadapter.Download, error) {
	return s.open(token)
}

// fileDownload is a download that writes content, then fails with fail;
// size, if set, is the size it declares instead of content's.
type fileDownload struct {
	name    string
	content string
	size    int64
	fail    error
}

func (d fileDownload) Name() string { return d.name }
func (d fileDownload) Len() int64 {
	if d.size > 0 {
		return d.size
	}
	return int64(len(d.content))
}
func (d fileDownload) WriteTo(_ context.Context, w io.Writer) error {
	if _, err := io.WriteString(w, d.content); err != nil {
		return err
	}
	return d.fail
}

func serve(t *testing.T, s *stub, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	httpadapter.Register(mux, s, slog.New(slog.DiscardHandler))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func asOwner(req *http.Request, tenantID uuid.UUID) *http.Request {
	return req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{TenantID: tenantID, UserID: uuid.Must(uuid.NewV7()), Role: "owner"}))
}

func readyExport(t *testing.T, tenantID uuid.UUID) *domain.Export {
	t.Helper()
	e, err := domain.NewExport(tenantID, uuid.Must(uuid.NewV7()), now)
	require.NoError(t, err)
	require.NoError(t, e.Complete(2048, now))
	return e
}

func TestDataExportHandlers(t *testing.T) {
	tenantID := uuid.Must(uuid.NewV7())

	t.Run("pedir una exportación responde 202 pendiente con el tenant del token", func(t *testing.T) {
		var got app.Actor
		s := &stub{request: func(a app.Actor) (*domain.Export, error) {
			got = a
			return domain.NewExport(a.TenantID, a.UserID, now)
		}}
		rec := serve(t, s, asOwner(httptest.NewRequest(http.MethodPost, "/api/v1/data-exports", nil), tenantID))
		require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
		require.Equal(t, tenantID, got.TenantID)
		require.Contains(t, rec.Body.String(), `"status":"pending"`)
		require.NotContains(t, rec.Body.String(), "expires_at")
	})

	t.Run("una exportación en curso responde 409", func(t *testing.T) {
		s := &stub{request: func(app.Actor) (*domain.Export, error) { return nil, domain.ErrExportInProgress }}
		rec := serve(t, s, asOwner(httptest.NewRequest(http.MethodPost, "/api/v1/data-exports", nil), tenantID))
		require.Equal(t, http.StatusConflict, rec.Code)
		require.Contains(t, rec.Body.String(), `"code":"export_in_progress"`)
	})

	t.Run("lista las exportaciones con su vencimiento y tamaño", func(t *testing.T) {
		e := readyExport(t, tenantID)
		s := &stub{list: func(app.Actor) ([]*domain.Export, error) { return []*domain.Export{e}, nil }}
		rec := serve(t, s, asOwner(httptest.NewRequest(http.MethodGet, "/api/v1/data-exports", nil), tenantID))
		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"items":[{"id":"`+e.ID().String()+`","status":"ready","requested_at":"2026-11-23T15:00:00Z",
			"expires_at":"2026-11-30T15:00:00Z","size":2048}]}`, rec.Body.String())
	})

	t.Run("el enlace es la ruta de descarga con su token", func(t *testing.T) {
		id := uuid.Must(uuid.NewV7())
		s := &stub{link: func(_ app.Actor, got uuid.UUID) (app.DownloadLink, error) {
			require.Equal(t, id, got)
			return app.DownloadLink{Token: "abc.def", ExpiresAt: now.Add(15 * time.Minute)}, nil
		}}
		rec := serve(t, s, asOwner(httptest.NewRequest(http.MethodPost, "/api/v1/data-exports/"+id.String()+"/link", nil), tenantID))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.JSONEq(t, `{"url":"/api/v1/data-exports/download?token=abc.def","expires_at":"2026-11-23T15:15:00Z"}`, rec.Body.String())
	})

	t.Run("sin sesión las operaciones del dueño responden 401", func(t *testing.T) {
		rec := serve(t, &stub{}, httptest.NewRequest(http.MethodGet, "/api/v1/data-exports", nil))
		require.Equal(t, http.StatusUnauthorized, rec.Code)
	})
}

func TestDownloadDataExport(t *testing.T) {
	t.Run("descarga el ZIP sin sesión con su nombre y tamaño", func(t *testing.T) {
		s := &stub{open: func(token string) (httpadapter.Download, error) {
			require.Equal(t, "abc.def", token)
			return fileDownload{name: "cuadra-datos-2026-11-23.zip", content: "PK-zip"}, nil
		}}
		rec := serve(t, s, httptest.NewRequest(http.MethodGet, "/api/v1/data-exports/download?token=abc.def", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "application/zip", rec.Header().Get("Content-Type"))
		require.Equal(t, `attachment; filename="cuadra-datos-2026-11-23.zip"`, rec.Header().Get("Content-Disposition"))
		require.Equal(t, "6", rec.Header().Get("Content-Length"))
		require.Equal(t, "PK-zip", rec.Body.String())
	})

	t.Run("traduce los errores del enlace y de la exportación", func(t *testing.T) {
		for err, want := range map[error]struct {
			status int
			code   string
		}{
			domain.ErrInvalidLink:    {http.StatusNotFound, "invalid_link"},
			domain.ErrExportNotFound: {http.StatusNotFound, "export_not_found"},
			domain.ErrLinkExpired:    {http.StatusGone, "link_expired"},
			domain.ErrExportExpired:  {http.StatusGone, "export_expired"},
			domain.ErrExportNotReady: {http.StatusConflict, "export_not_ready"},
		} {
			s := &stub{open: func(string) (httpadapter.Download, error) { return nil, err }}
			rec := serve(t, s, httptest.NewRequest(http.MethodGet, "/api/v1/data-exports/download?token=x", nil))
			require.Equal(t, want.status, rec.Code, err.Error())
			require.Contains(t, rec.Body.String(), `"code":"`+want.code+`"`)
		}
	})

	t.Run("un error a mitad de la descarga corta la respuesta y el cliente lo nota", func(t *testing.T) {
		s := &stub{open: func(string) (httpadapter.Download, error) {
			return fileDownload{name: "x.zip", content: strings.Repeat("a", 10), size: 20, fail: errors.New("db down")}, nil
		}}
		mux := http.NewServeMux()
		httpadapter.Register(mux, s, slog.New(slog.DiscardHandler))
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)

		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/v1/data-exports/download?token=x", nil)
		require.NoError(t, err)
		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		require.ErrorIs(t, err, io.ErrUnexpectedEOF, "el ZIP queda incompleto, no se ve como completo")
		require.Equal(t, strings.Repeat("a", 10), string(body))
	})
}
