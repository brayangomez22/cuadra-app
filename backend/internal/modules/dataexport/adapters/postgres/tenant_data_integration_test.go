//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/dbtest"
)

// snapshot runs fn with the tenant's data.
func (f *fixture) snapshot(t *testing.T, tenant uuid.UUID, fn func(domain.TenantData)) {
	t.Helper()
	require.NoError(t, f.source.Snapshot(t.Context(), tenant, func(_ context.Context, d domain.TenantData) error {
		fn(d)
		return nil
	}))
}

// seedDocumentFile stores an electronic document of tenant with one file,
// as the superuser and without the foreign keys to its sale and resolution
// (session_replication_role): the export only reads the files.
func seedDocumentFile(t *testing.T, tenant uuid.UUID, kind, content string) uuid.UUID {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), dbtest.Shared(t).SuperuserURL)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	id, other := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	tx, err := conn.Begin(t.Context())
	require.NoError(t, err)
	exec := func(sql string, args ...any) {
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	exec("SET LOCAL session_replication_role = replica")
	exec(`INSERT INTO electronic_documents (id, tenant_id, sale_id, created_by, kind, resolution_id, prefix, number, issued_at, status, updated_at)
		VALUES ($1, $2, $3, $3, 'pos', $3, 'POS', 1, now(), 'pending', now())`, id, tenant, other)
	exec("INSERT INTO electronic_document_files (tenant_id, document_id, kind, content, created_at) VALUES ($1, $2, $3, $4, now())",
		tenant, id, kind, []byte(content))
	require.NoError(t, tx.Commit(t.Context()))
	return id
}

func TestSourceTables(t *testing.T) {
	f := newFixture(t)
	tenant, _ := f.seed(t, "Ferretería El Tornillo", "ferreteria")

	t.Run("toda tabla con tenant_id está exportada o excluida con motivo", func(t *testing.T) {
		f.snapshot(t, tenant, func(d domain.TenantData) {
			tables, err := d.Tables(t.Context())
			require.NoError(t, err)
			names := make([]string, 0, len(tables))
			for _, tb := range tables {
				names = append(names, tb.Name)
			}
			require.Contains(t, names, "stock_movements")
			require.Contains(t, names, domain.TenantTable)
			_, unknown := domain.PlanContents(tables)
			require.Empty(t, unknown, "clasifique estas tablas en dataexport/domain/contents.go")
		})
	})
}

func TestSourceCopy(t *testing.T) {
	f := newFixture(t)
	hardware, _ := f.seed(t, "Ferretería El Tornillo", "ferreteria")
	clothing, _ := f.seed(t, "Almacén La Moda", "ropa_calzado")
	segment := func(tenant uuid.UUID, name string) {
		f.exec(t, tenant, "INSERT INTO customer_segments (id, tenant_id, name, created_at) VALUES ($1, $2, $3, now())",
			uuid.Must(uuid.NewV7()), tenant, name)
	}
	segment(hardware, "Maestro de obra")
	segment(clothing, "Colegio")

	dump := func(t *testing.T, tenant uuid.UUID, table string) string {
		t.Helper()
		var out bytes.Buffer
		f.snapshot(t, tenant, func(d domain.TenantData) {
			tables, err := d.Tables(t.Context())
			require.NoError(t, err)
			contents, _ := domain.PlanContents(tables)
			for _, td := range contents.Tables {
				if td.Table == table {
					require.NoError(t, d.CopyCSV(t.Context(), td, &out))
				}
			}
		})
		return out.String()
	}

	t.Run("aislamiento: la exportación de una ferretería no incluye filas de un almacén de ropa", func(t *testing.T) {
		csv := dump(t, hardware, "customer_segments")
		require.Contains(t, csv, "Maestro de obra")
		require.NotContains(t, csv, "Colegio")
		require.Contains(t, dump(t, clothing, "customer_segments"), "Colegio")
	})

	t.Run("la empresa sale con su propia fila y los usuarios sin el hash de la contraseña", func(t *testing.T) {
		tenants := dump(t, hardware, domain.TenantTable)
		require.Contains(t, tenants, "Ferretería El Tornillo")
		require.NotContains(t, tenants, "Almacén La Moda")

		users := dump(t, hardware, "users")
		require.Contains(t, users, "dueno@negocio.co")
		require.NotContains(t, users, "argon2id")
		require.NotContains(t, users, "password_hash")
	})

	t.Run("los XML y PDF de los documentos electrónicos salen como archivos de su empresa", func(t *testing.T) {
		hardwareDoc := seedDocumentFile(t, hardware, "xml", "<Invoice>ferretería</Invoice>")
		seedDocumentFile(t, clothing, "pdf", "%PDF ropa")
		files := map[string]string{}
		f.snapshot(t, hardware, func(d domain.TenantData) {
			require.NoError(t, d.EachDocumentFile(t.Context(), func(id uuid.UUID, kind string, content []byte) error {
				files[domain.DocumentFileName(id, kind)] = string(content)
				return nil
			}))
		})
		require.Equal(t, map[string]string{domain.DocumentFileName(hardwareDoc, "xml"): "<Invoice>ferretería</Invoice>"}, files)
	})
}
