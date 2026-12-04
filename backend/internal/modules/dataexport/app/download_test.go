package app_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/app"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
)

// ready returns an export that finished.
func (e *env) ready(t *testing.T) *domain.Export {
	t.Helper()
	e.source.addRow(e.owner.TenantID, "products", []string{"id"}, "p1")
	export := e.requested(t)
	require.NoError(t, e.svc.RunExport(t.Context(), export.TenantID(), export.ID(), false))
	return e.stored(t, export)
}

func TestDownload(t *testing.T) {
	t.Run("el enlace de una exportación lista descarga su ZIP completo", func(t *testing.T) {
		e := newEnv(t)
		export := e.ready(t)
		link, err := e.svc.CreateDownloadLink(t.Context(), e.owner, export.ID())
		require.NoError(t, err)
		require.Equal(t, testNow.Add(domain.LinkLifetime), link.ExpiresAt)

		download, err := e.svc.OpenDownload(t.Context(), link.Token)
		require.NoError(t, err)
		require.Equal(t, export.Size(), download.Size)
		require.Equal(t, "cuadra-datos-2026-11-23.zip", download.FileName)

		var got bytes.Buffer
		require.NoError(t, download.WriteTo(t.Context(), &got))
		require.Equal(t, export.Size(), int64(got.Len()))
		require.Equal(t, int64(1), e.counter(t, "cuadra.dataexport.downloads", "", ""))
	})

	t.Run("el enlace de una exportación vencida o sin terminar se rechaza", func(t *testing.T) {
		e := newEnv(t)
		pending := e.requested(t)
		_, err := e.svc.CreateDownloadLink(t.Context(), e.owner, pending.ID())
		require.ErrorIs(t, err, domain.ErrExportNotReady)

		require.NoError(t, e.svc.RunExport(t.Context(), pending.TenantID(), pending.ID(), false))
		e.now = testNow.Add(domain.ExportLifetime + time.Hour)
		_, err = e.svc.CreateDownloadLink(t.Context(), e.owner, pending.ID())
		require.ErrorIs(t, err, domain.ErrExportExpired)
	})

	t.Run("un enlace no sirve para otra empresa ni después de vencer", func(t *testing.T) {
		e := newEnv(t)
		export := e.ready(t)
		other := app.Actor{TenantID: uuid.Must(uuid.NewV7()), UserID: uuid.Must(uuid.NewV7())}
		_, err := e.svc.CreateDownloadLink(t.Context(), other, export.ID())
		require.ErrorIs(t, err, domain.ErrExportNotFound)

		link, err := e.svc.CreateDownloadLink(t.Context(), e.owner, export.ID())
		require.NoError(t, err)
		e.now = link.ExpiresAt
		_, err = e.svc.OpenDownload(t.Context(), link.Token)
		require.ErrorIs(t, err, domain.ErrLinkExpired)

		_, err = e.svc.OpenDownload(t.Context(), "alterado."+link.Token)
		require.ErrorIs(t, err, domain.ErrInvalidLink)
	})

	t.Run("un enlace vigente de una exportación que ya venció no descarga", func(t *testing.T) {
		e := newEnv(t)
		export := e.ready(t)
		e.now = export.ExpiresAt().Add(-time.Minute)
		link, err := e.svc.CreateDownloadLink(t.Context(), e.owner, export.ID())
		require.NoError(t, err)
		e.now = export.ExpiresAt()
		_, err = e.svc.OpenDownload(t.Context(), link.Token)
		require.ErrorIs(t, err, domain.ErrExportExpired)
	})
}
