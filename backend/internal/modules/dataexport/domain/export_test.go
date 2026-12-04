package domain_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
)

var requestedAt = time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC)

func newExport(t *testing.T) *domain.Export {
	t.Helper()
	e, err := domain.NewExport(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), requestedAt)
	require.NoError(t, err)
	return e
}

func readyExport(t *testing.T) *domain.Export {
	t.Helper()
	e := newExport(t)
	require.NoError(t, e.Complete(2048, requestedAt.Add(time.Minute)))
	return e
}

func TestNewExport(t *testing.T) {
	t.Run("una exportación nueva queda pendiente", func(t *testing.T) {
		e := newExport(t)
		require.Equal(t, domain.StatusPending, e.Status())
		require.True(t, e.IsPending())
		require.Equal(t, requestedAt, e.RequestedAt())
		require.NotEqual(t, uuid.Nil, e.ID())
	})

	t.Run("rechaza una exportación sin empresa o sin quién la pidió", func(t *testing.T) {
		_, err := domain.NewExport(uuid.Nil, uuid.Must(uuid.NewV7()), requestedAt)
		require.ErrorIs(t, err, domain.ErrMissingIDs)
		_, err = domain.NewExport(uuid.Must(uuid.NewV7()), uuid.Nil, requestedAt)
		require.ErrorIs(t, err, domain.ErrMissingIDs)
	})
}

func TestExportLifecycle(t *testing.T) {
	t.Run("una exportación lista vence a los 7 días", func(t *testing.T) {
		e := readyExport(t)
		require.Equal(t, domain.StatusReady, e.Status())
		require.Equal(t, int64(2048), e.Size())
		require.Equal(t, requestedAt.Add(time.Minute).Add(7*24*time.Hour), e.ExpiresAt())

		require.NoError(t, e.Downloadable(e.ExpiresAt().Add(-time.Second)))
		require.ErrorIs(t, e.Downloadable(e.ExpiresAt()), domain.ErrExportExpired)
	})

	t.Run("una exportación pendiente o fallida no se descarga", func(t *testing.T) {
		pending := newExport(t)
		require.ErrorIs(t, pending.Downloadable(requestedAt), domain.ErrExportNotReady)

		failed := newExport(t)
		require.NoError(t, failed.Fail("timeout", requestedAt.Add(time.Minute)))
		require.Equal(t, domain.StatusFailed, failed.Status())
		require.Equal(t, "timeout", failed.Failure())
		require.ErrorIs(t, failed.Downloadable(requestedAt), domain.ErrExportNotReady)
	})

	t.Run("una exportación terminada no se completa ni falla otra vez", func(t *testing.T) {
		e := readyExport(t)
		require.ErrorIs(t, e.Complete(10, requestedAt), domain.ErrExportFinished)
		require.ErrorIs(t, e.Fail("x", requestedAt), domain.ErrExportFinished)
	})

	t.Run("rechaza completar una exportación vacía", func(t *testing.T) {
		require.ErrorIs(t, newExport(t).Complete(0, requestedAt), domain.ErrEmptyExport)
	})

	t.Run("solo vence una exportación lista cuyo plazo pasó", func(t *testing.T) {
		e := readyExport(t)
		require.ErrorIs(t, e.Expire(e.ExpiresAt().Add(-time.Second)), domain.ErrExportNotExpired)
		require.NoError(t, e.Expire(e.ExpiresAt()))
		require.Equal(t, domain.StatusExpired, e.Status())
		require.ErrorIs(t, e.Downloadable(e.ExpiresAt()), domain.ErrExportExpired)

		require.ErrorIs(t, newExport(t).Expire(requestedAt.Add(30*24*time.Hour)), domain.ErrExportNotExpired)
	})

	t.Run("restaura una exportación guardada", func(t *testing.T) {
		e := readyExport(t)
		restored, err := domain.RestoreExport(e.Snapshot())
		require.NoError(t, err)
		require.Equal(t, e.Snapshot(), restored.Snapshot())

		s := e.Snapshot()
		s.Status = "archived"
		_, err = domain.RestoreExport(s)
		require.ErrorIs(t, err, domain.ErrInvalidStatus)
	})
}

func TestReadme(t *testing.T) {
	t.Run("el LEEME dice la fecha en hora de Colombia y que conserve sus documentos", func(t *testing.T) {
		text := domain.Readme(requestedAt)
		require.Contains(t, text, "2026-11-23 10:00")
		require.Contains(t, text, "Conserve sus documentos electrónicos")
	})
}
