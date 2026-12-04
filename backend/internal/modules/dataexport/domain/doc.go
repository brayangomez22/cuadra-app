// Package domain holds the data export's rules: an export's lifecycle
// (pending, ready, failed, expired) and how long it lasts, the signed link
// that downloads it, and which tables and columns of the tenant it carries.
// Every table with tenant_id must be classified here: a table nobody
// classified is left out of the export and reported, never exported by
// default, so a new table with a secret column cannot leak.
package domain
