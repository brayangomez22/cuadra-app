package domain

import (
	"cmp"
	"maps"
	"slices"

	"github.com/google/uuid"
)

// Table is a table of the database with its columns, in order.
type Table struct {
	Name    string
	Columns []string
}

// TableDump is a table the export writes as CSV: the columns it carries
// and the file name inside the ZIP.
type TableDump struct {
	Table    string
	Columns  []string
	FileName string
}

// Contents is what an export carries, besides the electronic documents'
// files (DocumentFileName).
type Contents struct {
	Tables []TableDump
}

// Classification is the decision taken for a table: exported whole,
// exported without some columns, or left out, with why.
type Classification struct {
	Table           string
	Excluded        bool
	ExcludedColumns []string
	Reason          string
}

// TenantTable is the tenants table itself: it has no tenant_id (its id is
// the tenant), so the export reads only the tenant's own row.
const TenantTable = "tenants"

// DocumentFilesTable holds the XML and PDF of the electronic documents,
// which the export carries as files and not inside a CSV.
const DocumentFilesTable = "electronic_document_files"

// classified is the decision for every table with the tenant's data. A new
// table must be added here (a test of the schema checks it): until then the
// export leaves it out, so a secret in it never leaks by default.
var classified = withExported(map[string]Classification{
	"refresh_tokens":              {Excluded: true, Reason: "sessions: a copy of the data must not open a session"},
	"password_resets":             {Excluded: true, Reason: "password reset links: credentials, not business data"},
	"user_invitations":            {Excluded: true, Reason: "invitation links: credentials, not business data"},
	"invoicing_provider_accounts": {Excluded: true, Reason: "the technology provider's token, encrypted: a credential"},
	"data_exports":                {Excluded: true, Reason: "the exports themselves"},
	"data_export_chunks":          {Excluded: true, Reason: "the exports' own files"},
	"users":                       {ExcludedColumns: []string{"password_hash"}, Reason: "a password hash is a credential"},
	"imports":                     {ExcludedColumns: []string{"file"}, Reason: "the uploaded file is the tenant's own copy and is purged after 30 days"},
	DocumentFilesTable:            {ExcludedColumns: []string{"content"}, Reason: "the XML and PDF go as files (documentos/)"},
})

// exported are the tables exported whole.
var exported = []string{
	TenantTable, "attribute_definitions", "audit_events", "cash_movements", "cash_session_counts",
	"cash_session_payments", "cash_sessions", "categories", "credit_accounts", "customer_payment_allocations",
	"customer_payments", "customer_segments", "customers", "electronic_documents", "feedback", "import_errors",
	"inventory_settings", "invoicing_settings", "locations", "numbering_resolutions", "onboarding_dismissals",
	"product_variants", "products", "purchase_lines", "purchases", "receivables", "reorder_rules", "sale_lines",
	"sale_payments", "sale_sequences", "sales", "sales_settings", "stock_count_entries", "stock_count_lines",
	"stock_counts", "stock_levels", "stock_movements", "supplier_payments", "suppliers", "tenant_feature_flags",
	"tenant_modules", "units_of_measure", "variant_axes", "variant_units",
}

func withExported(m map[string]Classification) map[string]Classification {
	for _, name := range exported {
		m[name] = Classification{}
	}
	return m
}

// Classified returns the decision for every known table, by name.
func Classified() []Classification {
	out := make([]Classification, 0, len(classified))
	for _, name := range slices.Sorted(maps.Keys(classified)) {
		c := classified[name]
		c.Table = name
		out = append(out, c)
	}
	return out
}

// PlanContents decides which of tables the export writes, and which
// columns, sorted by name. It also returns the tables nobody classified:
// they are left out.
func PlanContents(tables []Table) (Contents, []string) {
	var contents Contents
	var unknown []string
	for _, t := range slices.SortedFunc(slices.Values(tables), func(a, b Table) int { return cmp.Compare(a.Name, b.Name) }) {
		c, ok := classified[t.Name]
		switch {
		case !ok:
			unknown = append(unknown, t.Name)
		case !c.Excluded:
			cols := slices.DeleteFunc(slices.Clone(t.Columns), func(col string) bool { return slices.Contains(c.ExcludedColumns, col) })
			contents.Tables = append(contents.Tables, TableDump{Table: t.Name, Columns: cols, FileName: "tablas/" + t.Name + ".csv"})
		}
	}
	return contents, unknown
}

// DocumentFileName is the name in the ZIP of an electronic document's file
// of kind (xml or pdf).
func DocumentFileName(documentID uuid.UUID, kind string) string {
	return "documentos/" + documentID.String() + "." + kind
}
