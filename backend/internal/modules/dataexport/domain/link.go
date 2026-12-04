package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"strings"
	"time"

	"github.com/google/uuid"
)

// LinkLifetime is how long a download link works: long enough to start a
// download, short enough that a link copied somewhere else soon stops
// working. The owner asks for another one from the app.
const LinkLifetime = 15 * time.Minute

const (
	minLinkKey     = 32
	linkPayloadLen = 16 + 16 + 8
)

// Link is what a signed download link grants: downloading one export of
// one tenant until ExpiresAt.
type Link struct {
	TenantID, ExportID uuid.UUID
	ExpiresAt          time.Time
}

// LinkSigner signs and verifies download links with HMAC-SHA256. A link is
// the tenant, the export and the expiry, in base64url, then a dot and its
// signature: the download needs no session, and the tenant still comes
// from an authenticated request (only the owner's request signs one).
type LinkSigner struct {
	key []byte
}

// NewLinkSigner builds a signer with key (ErrWeakLinkKey under 32 bytes).
func NewLinkSigner(key []byte) (LinkSigner, error) {
	if len(key) < minLinkKey {
		return LinkSigner{}, ErrWeakLinkKey
	}
	return LinkSigner{key: append([]byte(nil), key...)}, nil
}

// Sign returns a link to the export, valid for LinkLifetime from now, and
// when it expires.
func (s LinkSigner) Sign(tenantID, exportID uuid.UUID, now time.Time) (string, time.Time) {
	expiresAt := now.UTC().Add(LinkLifetime).Truncate(time.Second)
	payload := make([]byte, 0, linkPayloadLen)
	payload = append(payload, tenantID[:]...)
	payload = append(payload, exportID[:]...)
	payload, _ = binary.Append(payload, binary.BigEndian, expiresAt.Unix()) // a fixed-size int64 never fails
	enc := base64.RawURLEncoding
	return enc.EncodeToString(payload) + "." + enc.EncodeToString(s.mac(payload)), expiresAt
}

// Verify returns what a link grants at now: ErrInvalidLink if it was
// altered or not signed with this key, ErrLinkExpired past its expiry.
func (s LinkSigner) Verify(token string, now time.Time) (Link, error) {
	enc := base64.RawURLEncoding
	rawPayload, rawSig, ok := strings.Cut(token, ".")
	if !ok {
		return Link{}, ErrInvalidLink
	}
	payload, err := enc.DecodeString(rawPayload)
	if err != nil || len(payload) != linkPayloadLen {
		return Link{}, ErrInvalidLink
	}
	sig, err := enc.DecodeString(rawSig)
	if err != nil || !hmac.Equal(sig, s.mac(payload)) {
		return Link{}, ErrInvalidLink
	}
	var unix int64
	if _, err := binary.Decode(payload[32:], binary.BigEndian, &unix); err != nil {
		return Link{}, ErrInvalidLink
	}
	link := Link{TenantID: uuid.UUID(payload[:16]), ExportID: uuid.UUID(payload[16:32]), ExpiresAt: time.Unix(unix, 0).UTC()}
	if !now.Before(link.ExpiresAt) {
		return Link{}, ErrLinkExpired
	}
	return link, nil
}

func (s LinkSigner) mac(payload []byte) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write(payload)
	return m.Sum(nil)
}
