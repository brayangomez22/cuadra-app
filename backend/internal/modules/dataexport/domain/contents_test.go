package domain_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
)

func TestPlanContents(t *testing.T) {
	t.Run("exporta las tablas conocidas sin las columnas con secretos ni binarios", func(t *testing.T) {
		contents, unknown := domain.PlanContents([]domain.Table{
			{Name: "users", Columns: []string{"id", "tenant_id", "email", "password_hash", "role"}},
			{Name: "products", Columns: []string{"id", "tenant_id", "name"}},
			{Name: "imports", Columns: []string{"id", "tenant_id", "file", "status"}},
			{Name: "electronic_document_files", Columns: []string{"tenant_id", "document_id", "kind", "content"}},
		})
		require.Empty(t, unknown)
		require.Equal(t, []domain.TableDump{
			{Table: "electronic_document_files", Columns: []string{"tenant_id", "document_id", "kind"}, FileName: "tablas/electronic_document_files.csv"},
			{Table: "imports", Columns: []string{"id", "tenant_id", "status"}, FileName: "tablas/imports.csv"},
			{Table: "products", Columns: []string{"id", "tenant_id", "name"}, FileName: "tablas/products.csv"},
			{Table: "users", Columns: []string{"id", "tenant_id", "email", "role"}, FileName: "tablas/users.csv"},
		}, contents.Tables)
	})

	t.Run("no exporta las tablas de sesiones, enlaces, credenciales ni la propia exportación", func(t *testing.T) {
		var tables []domain.Table
		for _, name := range []string{"refresh_tokens", "password_resets", "user_invitations",
			"invoicing_provider_accounts", "data_exports", "data_export_chunks"} {
			tables = append(tables, domain.Table{Name: name, Columns: []string{"tenant_id"}})
		}
		contents, unknown := domain.PlanContents(tables)
		require.Empty(t, unknown)
		require.Empty(t, contents.Tables)
	})

	t.Run("una tabla sin clasificar no se exporta y se informa", func(t *testing.T) {
		contents, unknown := domain.PlanContents([]domain.Table{
			{Name: "stock_movements", Columns: []string{"tenant_id"}},
			{Name: "tabla_nueva", Columns: []string{"tenant_id", "secreto"}},
		})
		require.Equal(t, []string{"tabla_nueva"}, unknown)
		require.Len(t, contents.Tables, 1)
		require.Equal(t, "stock_movements", contents.Tables[0].Table)
	})

	t.Run("toda tabla clasificada dice por qué se excluye lo que se excluye", func(t *testing.T) {
		for _, c := range domain.Classified() {
			if c.Excluded || len(c.ExcludedColumns) > 0 {
				require.NotEmpty(t, c.Reason, c.Table)
			}
		}
	})

	t.Run("los documentos electrónicos salen como archivos con su ID y tipo", func(t *testing.T) {
		id := uuid.MustParse("019a0000-0000-7000-8000-000000000001")
		require.Equal(t, "documentos/019a0000-0000-7000-8000-000000000001.xml", domain.DocumentFileName(id, "xml"))
		require.Equal(t, "documentos/019a0000-0000-7000-8000-000000000001.pdf", domain.DocumentFileName(id, "pdf"))
	})
}
