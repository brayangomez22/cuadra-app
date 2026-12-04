package app_test

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
)

// requested asks for an export of the owner's tenant.
func (e *env) requested(t *testing.T) *domain.Export {
	t.Helper()
	export, err := e.svc.RequestExport(t.Context(), e.owner)
	require.NoError(t, err)
	return export
}

// stored reads an export back.
func (e *env) stored(t *testing.T, export *domain.Export) *domain.Export {
	t.Helper()
	got, err := e.exports.Get(t.Context(), export.TenantID(), export.ID())
	require.NoError(t, err)
	return got
}

// unzip joins an export's parts and returns its files by name.
func (e *env) unzip(t *testing.T, export *domain.Export) map[string]string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, e.chunks.Each(t.Context(), export.TenantID(), export.ID(), func(p []byte) error {
		_, err := buf.Write(p)
		return err
	}))
	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range r.File {
		rc, err := f.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		files[f.Name] = string(content)
	}
	return files
}

func TestRunExport(t *testing.T) {
	cases := []struct{ business, product, customer string }{
		{"ferretería", "Tornillo drywall 6x1", "Constructora Andina"},
		{"almacén de ropa", "Camiseta básica M", "Colegio San José"},
	}
	for _, c := range cases {
		t.Run("la exportación trae las tablas, los documentos y el LEEME, sin secretos: "+c.business, func(t *testing.T) {
			e := newEnv(t)
			other := uuid.Must(uuid.NewV7())
			docID := uuid.Must(uuid.NewV7())
			e.source.addRow(e.owner.TenantID, "products", []string{"id", "name"}, "p1", c.product)
			e.source.addRow(other, "products", []string{"id", "name"}, "p2", "De otra empresa")
			e.source.addRow(e.owner.TenantID, "customers", []string{"id", "name"}, "c1", c.customer)
			e.source.addRow(e.owner.TenantID, "users", []string{"email", "password_hash"}, "dueno@example.com", "$argon2id$secreto")
			e.source.addRow(e.owner.TenantID, "refresh_tokens", []string{"token_hash"}, "sesion")
			e.source.files = append(e.source.files,
				fakeDocFile{tenantID: e.owner.TenantID, documentID: docID, kind: "xml", content: []byte("<Invoice/>")},
				fakeDocFile{tenantID: other, documentID: uuid.Must(uuid.NewV7()), kind: "xml", content: []byte("<Otra/>")})

			export := e.requested(t)
			require.NoError(t, e.svc.RunExport(t.Context(), export.TenantID(), export.ID(), false))

			files := e.unzip(t, export)
			require.Equal(t, "id,name\np1,"+c.product+"\n", files["tablas/products.csv"])
			require.Equal(t, "id,name\nc1,"+c.customer+"\n", files["tablas/customers.csv"])
			require.Equal(t, "email\ndueno@example.com\n", files["tablas/users.csv"])
			require.Equal(t, "<Invoice/>", files[domain.DocumentFileName(docID, "xml")])
			require.Contains(t, files, domain.ReadmeName)
			require.NotContains(t, files, "tablas/refresh_tokens.csv")
			require.Len(t, files, 5)

			got := e.stored(t, export)
			require.Equal(t, domain.StatusReady, got.Status())
			require.Positive(t, got.Size())
			require.Greater(t, e.chunks.count(export.ID()), 1, "el ZIP ocupa varias partes")
			require.Equal(t, int64(1), e.counter(t, "cuadra.dataexport.exports", "status", "ready"))
		})
	}

	t.Run("una tabla sin clasificar se omite y se cuenta", func(t *testing.T) {
		e := newEnv(t)
		e.source.addRow(e.owner.TenantID, "tabla_nueva", []string{"secreto"}, "x")
		export := e.requested(t)
		require.NoError(t, e.svc.RunExport(t.Context(), export.TenantID(), export.ID(), false))
		require.NotContains(t, e.unzip(t, export), "tablas/tabla_nueva.csv")
		require.Equal(t, int64(1), e.counter(t, "cuadra.dataexport.unclassified_tables", "table", "tabla_nueva"))
	})

	t.Run("un reintento del trabajo empieza de cero sin dejar partes viejas", func(t *testing.T) {
		e := newEnv(t)
		e.source.addRow(e.owner.TenantID, "products", []string{"id"}, "p1")
		e.source.addRow(e.owner.TenantID, "sales", []string{"id"}, "s1")
		e.source.failOn, e.source.fail = "sales", errDatabaseDown
		export := e.requested(t)

		require.ErrorIs(t, e.svc.RunExport(t.Context(), export.TenantID(), export.ID(), false), errDatabaseDown)
		require.Equal(t, domain.StatusPending, e.stored(t, export).Status(), "River lo reintenta")

		e.source.failOn = ""
		require.NoError(t, e.svc.RunExport(t.Context(), export.TenantID(), export.ID(), false))
		files := e.unzip(t, export)
		require.Equal(t, "id\np1\n", files["tablas/products.csv"])
		require.Equal(t, "id\ns1\n", files["tablas/sales.csv"])
	})

	t.Run("el último intento fallido deja la exportación fallida y se puede pedir otra", func(t *testing.T) {
		e := newEnv(t)
		e.source.addRow(e.owner.TenantID, "sales", []string{"id"}, "s1")
		e.source.failOn, e.source.fail = "sales", errDatabaseDown
		export := e.requested(t)

		require.NoError(t, e.svc.RunExport(t.Context(), export.TenantID(), export.ID(), true))
		got := e.stored(t, export)
		require.Equal(t, domain.StatusFailed, got.Status())
		require.NotEmpty(t, got.Failure())
		require.Equal(t, int64(1), e.counter(t, "cuadra.dataexport.exports", "status", "failed"))

		_, err := e.svc.RequestExport(t.Context(), e.owner)
		require.NoError(t, err)
	})

	t.Run("una exportación terminada no se genera otra vez", func(t *testing.T) {
		e := newEnv(t)
		export := e.requested(t)
		require.NoError(t, e.svc.RunExport(t.Context(), export.TenantID(), export.ID(), false))
		parts := e.chunks.count(export.ID())
		require.NoError(t, e.svc.RunExport(t.Context(), export.TenantID(), export.ID(), false))
		require.Equal(t, parts, e.chunks.count(export.ID()))
	})
}
