package server

import "github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport"

// dataExportLinkPurpose names the key the download links are signed with,
// derived from the access tokens' secret.
const dataExportLinkPurpose = "data-export-link"

// dataExport builds the export of all a tenant's data.
func (w *wiring) dataExport() (*dataexport.Module, error) {
	return dataexport.New(dataexport.Config{
		DB:             w.DB,
		Jobs:           w.Jobs,
		Workers:        w.Workers,
		Schedule:       w.Schedule,
		LinkKey:        w.Tokens.DeriveKey(dataExportLinkPurpose),
		Logger:         w.Log,
		TracerProvider: w.TracerProvider,
		MeterProvider:  w.MeterProvider,
		Now:            w.Now,
	})
}
