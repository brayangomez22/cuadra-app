package auth_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/platform/auth"
)

func TestDeriveKey(t *testing.T) {
	t.Run("deriva una llave de 32 bytes por propósito, distinta del secreto", func(t *testing.T) {
		j, _ := newJWT(t)
		links := j.DeriveKey("data-export-link")
		require.Len(t, links, 32)
		require.Equal(t, links, j.DeriveKey("data-export-link"), "la misma etiqueta da la misma llave")
		require.NotEqual(t, links, j.DeriveKey("otro-uso"))
		require.False(t, bytes.Contains(links, secret))
	})

	t.Run("otro secreto da otra llave", func(t *testing.T) {
		j, _ := newJWT(t)
		other, err := auth.NewJWT([]byte("otro-secreto-de-al-menos-32-bytes!!"), 15*time.Minute)
		require.NoError(t, err)
		require.NotEqual(t, j.DeriveKey("data-export-link"), other.DeriveKey("data-export-link"))
	})
}
