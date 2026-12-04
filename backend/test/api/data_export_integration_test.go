//go:build integration

package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// exportFlow is a tenant with a sale whose background jobs run.
func exportFlow(t *testing.T, ownerEmail string) *salesFlow {
	t.Helper()
	handler, tokens, jobClient := newAPIWithJobs(t)
	f := &salesFlow{handler: handler, tokens: tokens}
	f.setUp(t, ownerEmail)
	disableCashSession(t, f)
	rec := f.do(t, http.MethodPost, "/api/v1/sales", f.saleBody("2", "71400"), f.ownerToken)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.NoError(t, jobClient.Start(t.Context()))
	t.Cleanup(func() { _ = jobClient.Stop(t.Context()) })
	return f
}

type dataExport struct {
	ID, Status string
	Size       int64
}

// readyExport asks for an export and waits until its job finishes it.
func readyExport(t *testing.T, f *salesFlow) dataExport {
	t.Helper()
	rec := f.do(t, http.MethodPost, "/api/v1/data-exports", "", f.ownerToken)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	var requested dataExport
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &requested))
	var got dataExport
	require.Eventually(t, func() bool {
		rec := f.do(t, http.MethodGet, "/api/v1/data-exports", "", f.ownerToken)
		var page struct{ Items []dataExport }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
		got = page.Items[0]
		return got.ID == requested.ID && got.Status != "pending"
	}, 30*time.Second, 100*time.Millisecond)
	require.Equal(t, "ready", got.Status)
	return got
}

// download follows the signed link of an export, without a session.
func download(t *testing.T, f *salesFlow, exportID string) *http.Response {
	t.Helper()
	rec := f.do(t, http.MethodPost, "/api/v1/data-exports/"+exportID+"/link", "", f.ownerToken)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var link struct{ URL string }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &link))
	require.True(t, strings.HasPrefix(link.URL, "/api/v1/data-exports/download?token="))
	return f.do(t, http.MethodGet, link.URL, "", "").Result()
}

func TestDataExportFlow(t *testing.T) {
	f := exportFlow(t, "ana@exporta.co")

	t.Run("flujo completo: exportar, descargar y descomprimir", func(t *testing.T) {
		export := readyExport(t, f)
		resp := download(t, f, export.ID)
		defer func() { _ = resp.Body.Close() }()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		require.Equal(t, "application/zip", resp.Header.Get("Content-Type"))
		require.Contains(t, resp.Header.Get("Content-Disposition"), "cuadra-datos-")
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Len(t, body, int(export.Size))

		files := unzipped(t, body)
		require.Contains(t, files, "LEEME.txt")
		require.Contains(t, files["tablas/products.csv"], "Cemento gris 50kg")
		require.Contains(t, files["tablas/sales.csv"], f.tenantID.String())
		require.Contains(t, files["tablas/stock_movements.csv"], "sale_out")
		require.Contains(t, files["tablas/users.csv"], "ana@exporta.co")
		require.NotContains(t, files["tablas/users.csv"], "argon2id")
		require.NotContains(t, files, "tablas/refresh_tokens.csv")
		require.NotContains(t, files, "tablas/user_invitations.csv")
	})

	t.Run("solo el dueño exporta y otra empresa no ve la exportación", func(t *testing.T) {
		export := readyExport(t, f)
		require.Equal(t, http.StatusForbidden, f.do(t, http.MethodPost, "/api/v1/data-exports", "", f.cashierToken).Code)
		require.Equal(t, http.StatusForbidden, f.do(t, http.MethodGet, "/api/v1/data-exports", "", f.warehouseToken).Code)

		other := &salesFlow{handler: f.handler, tokens: f.tokens}
		otherToken, _ := other.signup(t, "otra@exporta.co")
		rec := f.do(t, http.MethodPost, "/api/v1/data-exports/"+export.ID+"/link", "", otherToken)
		require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
		rec = f.do(t, http.MethodGet, "/api/v1/data-exports", "", otherToken)
		require.JSONEq(t, `{"items":[]}`, rec.Body.String())
	})

	t.Run("un enlace alterado no descarga", func(t *testing.T) {
		rec := f.do(t, http.MethodGet, "/api/v1/data-exports/download?token=no.vale", "", "")
		require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), "invalid_link")
	})
}

func unzipped(t *testing.T, body []byte) map[string]string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	files := map[string]string{}
	for _, file := range r.File {
		rc, err := file.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		files[file.Name] = string(content)
	}
	return files
}
