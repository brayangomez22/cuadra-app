package postgres

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/adapters/postgres/sqlcgen"
	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/db"
)

// Source implements domain.Source: it reads a tenant's data within one
// read-only snapshot of its tenant (db.WithTenantSnapshot).
type Source struct{ db *db.DB }

// NewSource returns a Source on d.
func NewSource(d *db.DB) *Source { return &Source{db: d} }

// Snapshot calls fn with the tenant's data as of one instant.
func (s *Source) Snapshot(ctx context.Context, tenantID uuid.UUID, fn func(context.Context, domain.TenantData) error) error {
	return s.db.WithTenantSnapshot(ctx, tenantID, func(tx pgx.Tx) error {
		return fn(ctx, tenantData{tx: tx, tenantID: tenantID})
	})
}

// tenantData reads the tables of one tenant in its snapshot. Copying any
// table and streaming the documents' files cannot be sqlc queries (the
// table is a variable, and a :many query would hold every file in memory),
// so they are written by hand: the names come from the catalog and are
// quoted, and the tenant is a UUID that RLS restricts anyway.
type tenantData struct {
	tx       pgx.Tx
	tenantID uuid.UUID
}

// Tables lists the tables with the tenant's data, with their columns.
func (d tenantData) Tables(ctx context.Context) ([]domain.Table, error) {
	rows, err := sqlcgen.New(d.tx).TenantTables(ctx)
	if err != nil {
		return nil, fmt.Errorf("dataexport: list tables: %w", err)
	}
	out := make([]domain.Table, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Table{Name: row.TableName, Columns: row.Columns})
	}
	return out, nil
}

// CopyCSV writes the tenant's rows of a table as CSV with a header, with
// COPY: the rows stream from the database to w without being held.
func (d tenantData) CopyCSV(ctx context.Context, dump domain.TableDump, w io.Writer) error {
	cols := make([]string, 0, len(dump.Columns))
	for _, c := range dump.Columns {
		cols = append(cols, pgx.Identifier{c}.Sanitize())
	}
	key := "tenant_id"
	if dump.Table == domain.TenantTable {
		key = "id"
	}
	// #nosec G201 -- the names come from the catalog, quoted; the tenant is a UUID.
	sql := fmt.Sprintf("COPY (SELECT %s FROM %s WHERE %s = '%s') TO STDOUT WITH (FORMAT csv, HEADER)",
		strings.Join(cols, ", "), pgx.Identifier{"public", dump.Table}.Sanitize(), key, d.tenantID.String())
	if _, err := d.tx.Conn().PgConn().CopyTo(ctx, w, sql); err != nil {
		return fmt.Errorf("dataexport: copy %s: %w", dump.Table, err)
	}
	return nil
}

// documentFilesQuery streams the electronic documents' files, one row at a
// time.
const documentFilesQuery = `SELECT document_id, kind, content FROM electronic_document_files ORDER BY document_id, kind`

// EachDocumentFile calls fn with each electronic document's file.
func (d tenantData) EachDocumentFile(ctx context.Context, fn func(uuid.UUID, string, []byte) error) error {
	rows, err := d.tx.Query(ctx, documentFilesQuery)
	if err != nil {
		return fmt.Errorf("dataexport: read document files: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var kind string
		var content []byte
		if err := rows.Scan(&id, &kind, &content); err != nil {
			return fmt.Errorf("dataexport: read document file: %w", err)
		}
		if err := fn(id, kind, content); err != nil {
			return err
		}
	}
	return rows.Err()
}
