package domain_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
)

func signer(t *testing.T, key string) domain.LinkSigner {
	t.Helper()
	s, err := domain.NewLinkSigner([]byte(key))
	require.NoError(t, err)
	return s
}

func TestLinkSigner(t *testing.T) {
	key := strings.Repeat("k", 32)
	tenantID, exportID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	now := time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC)

	t.Run("rechaza una llave de menos de 32 bytes", func(t *testing.T) {
		_, err := domain.NewLinkSigner([]byte("corta"))
		require.ErrorIs(t, err, domain.ErrWeakLinkKey)
	})

	t.Run("un enlace firmado vale 15 minutos para su exportación", func(t *testing.T) {
		s := signer(t, key)
		token, expiresAt := s.Sign(tenantID, exportID, now)
		require.Equal(t, now.Add(15*time.Minute), expiresAt)

		link, err := s.Verify(token, now.Add(14*time.Minute))
		require.NoError(t, err)
		require.Equal(t, domain.Link{TenantID: tenantID, ExportID: exportID, ExpiresAt: expiresAt}, link)
	})

	t.Run("el enlace se rechaza si venció", func(t *testing.T) {
		s := signer(t, key)
		token, expiresAt := s.Sign(tenantID, exportID, now)
		_, err := s.Verify(token, expiresAt)
		require.ErrorIs(t, err, domain.ErrLinkExpired)
	})

	t.Run("el enlace se rechaza si se alteró o lo firmó otra llave", func(t *testing.T) {
		s := signer(t, key)
		token, _ := s.Sign(tenantID, exportID, now)
		other, _ := s.Sign(uuid.Must(uuid.NewV7()), exportID, now)
		payload, _, _ := strings.Cut(token, ".")
		_, otherSig, _ := strings.Cut(other, ".")

		for name, bad := range map[string]string{
			"firma de otro enlace": payload + "." + otherSig,
			"sin firma":            payload,
			"vacío":                "",
			"basura":               "no-es-un-enlace.xyz",
		} {
			_, err := s.Verify(bad, now)
			require.ErrorIs(t, err, domain.ErrInvalidLink, name)
		}

		_, err := signer(t, strings.Repeat("z", 32)).Verify(token, now)
		require.ErrorIs(t, err, domain.ErrInvalidLink)
	})
}
