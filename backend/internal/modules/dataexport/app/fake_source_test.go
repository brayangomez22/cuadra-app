package app_test

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/google/uuid"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
)

// fakeTable is a table of fakeSource: its columns and its rows by tenant.
type fakeTable struct {
	columns []string
	rows    map[uuid.UUID][][]string
}

// fakeDocFile is an electronic document's file of fakeSource.
type fakeDocFile struct {
	tenantID, documentID uuid.UUID
	kind                 string
	content              []byte
}

// fakeSource serves tables and files from memory; fail, if set, is
// returned while copying the table named failOn.
type fakeSource struct {
	tables map[string]*fakeTable
	files  []fakeDocFile
	failOn string
	fail   error
}

func newFakeSource() *fakeSource { return &fakeSource{tables: map[string]*fakeTable{}} }

func (f *fakeSource) addRow(tenantID uuid.UUID, table string, columns []string, values ...string) {
	t, ok := f.tables[table]
	if !ok {
		t = &fakeTable{columns: columns, rows: map[uuid.UUID][][]string{}}
		f.tables[table] = t
	}
	t.rows[tenantID] = append(t.rows[tenantID], values)
}

func (f *fakeSource) Snapshot(ctx context.Context, tenantID uuid.UUID, fn func(context.Context, domain.TenantData) error) error {
	return fn(ctx, fakeSnapshot{f: f, tenantID: tenantID})
}

type fakeSnapshot struct {
	f        *fakeSource
	tenantID uuid.UUID
}

func (s fakeSnapshot) Tables(context.Context) ([]domain.Table, error) {
	var out []domain.Table
	for name, t := range s.f.tables {
		out = append(out, domain.Table{Name: name, Columns: t.columns})
	}
	return out, nil
}

// CopyCSV writes the selected columns of the tenant's rows.
func (s fakeSnapshot) CopyCSV(_ context.Context, dump domain.TableDump, w io.Writer) error {
	if dump.Table == s.f.failOn {
		return s.f.fail
	}
	t := s.f.tables[dump.Table]
	var b strings.Builder
	b.WriteString(strings.Join(dump.Columns, ",") + "\n")
	for _, row := range t.rows[s.tenantID] {
		var cells []string
		for _, col := range dump.Columns {
			for i, c := range t.columns {
				if c == col {
					cells = append(cells, row[i])
				}
			}
		}
		b.WriteString(strings.Join(cells, ",") + "\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func (s fakeSnapshot) EachDocumentFile(_ context.Context, fn func(uuid.UUID, string, []byte) error) error {
	for _, file := range s.f.files {
		if file.tenantID != s.tenantID {
			continue
		}
		if err := fn(file.documentID, file.kind, file.content); err != nil {
			return err
		}
	}
	return nil
}

var errDatabaseDown = errors.New("database down")
