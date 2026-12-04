package app

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/brayangomez22/cuadra-app/backend/internal/modules/dataexport/domain"
	"github.com/brayangomez22/cuadra-app/backend/internal/platform/usecase"
)

// failureReason is what a failed export tells its owner: the cause is in
// the logs and the trace, never in the API.
const failureReason = "internal_error"

// RunExport generates the ZIP of a pending export: a LEEME, a CSV per
// classified table and the electronic documents' files, all read from one
// snapshot of the tenant's data and stored in parts. An export that
// already finished is left as is. A failure is returned so the job is
// retried from scratch (the parts of the attempt are cleared first);
// on the job's last attempt the export is marked failed instead, so the
// owner can ask for another.
func (s *Service) RunExport(ctx context.Context, tenantID, exportID uuid.UUID, lastAttempt bool) (err error) {
	ctx, span := s.spans.Start(ctx, "RunExport",
		attribute.String("tenant.id", tenantID.String()), attribute.String("export.id", exportID.String()))
	defer func() { usecase.End(span, err) }()

	export, err := s.exportOf(ctx, tenantID, exportID)
	if err != nil || !export.IsPending() {
		return err
	}
	span.SetAttributes(attribute.String("user.id", export.RequestedBy().String()))
	started := s.Now()
	size, err := s.generate(ctx, export)
	if err != nil {
		if !lastAttempt {
			return err
		}
		s.Logger.ErrorContext(ctx, "data export failed", slog.String("export_id", exportID.String()), slog.Any("error", err))
		return s.finish(ctx, export, export.Fail(failureReason, s.Now()), "failed")
	}
	if err := s.finish(ctx, export, export.Complete(size, s.Now()), "ready"); err != nil {
		return err
	}
	s.size.Record(ctx, float64(size))
	s.duration.Record(ctx, s.Now().Sub(started).Seconds())
	s.Logger.InfoContext(ctx, "data export ready", slog.String("export_id", exportID.String()), slog.Int64("bytes", size))
	return nil
}

// finish stores the export's final state, set by change, and counts it.
func (s *Service) finish(ctx context.Context, export *domain.Export, change error, status string) error {
	if change != nil {
		return change
	}
	if err := s.Exports.Save(ctx, export); err != nil {
		return err
	}
	s.count(ctx, status)
	return nil
}

// generate writes the export's ZIP to its parts and returns its size.
func (s *Service) generate(ctx context.Context, export *domain.Export) (int64, error) {
	if err := s.Chunks.Clear(ctx, export.TenantID(), export.ID()); err != nil {
		return 0, err
	}
	out := newChunkWriter(ctx, s.Chunks, export.TenantID(), export.ID(), s.ChunkSize)
	zw := zip.NewWriter(out)
	err := s.Source.Snapshot(ctx, export.TenantID(), func(ctx context.Context, data domain.TenantData) error {
		return s.writeContents(ctx, zw, data, s.Now())
	})
	if err != nil {
		return 0, err
	}
	if err := zw.Close(); err != nil {
		return 0, err
	}
	if err := out.Flush(); err != nil {
		return 0, err
	}
	return out.Written(), nil
}

// writeContents writes the LEEME, the tables and the documents' files.
func (s *Service) writeContents(ctx context.Context, zw *zip.Writer, data domain.TenantData, at time.Time) error {
	tables, err := data.Tables(ctx)
	if err != nil {
		return err
	}
	contents, unknown := domain.PlanContents(tables)
	s.reportUnknown(ctx, unknown)
	if err := writeEntry(zw, domain.ReadmeName, at, func(w io.Writer) error {
		_, err := io.WriteString(w, domain.Readme(at))
		return err
	}); err != nil {
		return err
	}
	for _, dump := range contents.Tables {
		if err := writeEntry(zw, dump.FileName, at, func(w io.Writer) error { return data.CopyCSV(ctx, dump, w) }); err != nil {
			return err
		}
	}
	return data.EachDocumentFile(ctx, func(documentID uuid.UUID, kind string, content []byte) error {
		return writeEntry(zw, domain.DocumentFileName(documentID, kind), at, func(w io.Writer) error {
			_, err := w.Write(content)
			return err
		})
	})
}

// reportUnknown warns about the tables left out because nobody classified
// them: a new table that domain.PlanContents does not know.
func (s *Service) reportUnknown(ctx context.Context, unknown []string) {
	if len(unknown) == 0 {
		return
	}
	for _, table := range unknown {
		s.unknown.Add(ctx, 1, metric.WithAttributes(attribute.String("table", table)))
	}
	s.Logger.WarnContext(ctx, "tables left out of a data export", slog.String("tables", strings.Join(unknown, ",")))
}

// writeEntry adds a compressed file to the ZIP, written by write.
func writeEntry(zw *zip.Writer, name string, at time.Time, write func(io.Writer) error) error {
	w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: at})
	if err != nil {
		return err
	}
	if err := write(w); err != nil {
		return errors.Join(errors.New("dataexport: write "+name), err)
	}
	return nil
}
