package app_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
)

func TestPurgeExpired(t *testing.T) {
	t.Run("borra el archivo de las exportaciones vencidas y conserva las vigentes", func(t *testing.T) {
		e := newEnv(t)
		old := e.ready(t)
		e.now = testNow.Add(3 * 24 * time.Hour)
		recent := e.ready(t)

		e.now = old.ExpiresAt()
		purged, err := e.svc.PurgeExpired(t.Context())
		require.NoError(t, err)
		require.Equal(t, 1, purged)

		require.Equal(t, domain.StatusExpired, e.stored(t, old).Status())
		require.Zero(t, e.chunks.count(old.ID()))
		require.Equal(t, domain.StatusReady, e.stored(t, recent).Status())
		require.Positive(t, e.chunks.count(recent.ID()))
		require.Equal(t, int64(1), e.counter(t, "cuadra.dataexport.exports", "status", "expired"))
		e.span(t, "dataexport.PurgeExpired")
	})
}
