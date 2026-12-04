-- name: CreateExport :exec
INSERT INTO data_exports (tenant_id, id, requested_by, status, requested_at)
VALUES ($1, $2, $3, $4, $5);

-- name: GetExport :one
SELECT tenant_id, id, requested_by, status, requested_at, finished_at, expires_at, size, failure
FROM data_exports
WHERE tenant_id = $1 AND id = $2;

-- name: ListExports :many
SELECT tenant_id, id, requested_by, status, requested_at, finished_at, expires_at, size, failure
FROM data_exports
WHERE tenant_id = $1
ORDER BY requested_at DESC, id DESC
LIMIT sqlc.arg(max_exports);

-- name: UpdateExport :execrows
UPDATE data_exports
SET status = $3, finished_at = $4, expires_at = $5, size = $6, failure = $7
WHERE tenant_id = $1 AND id = $2;

-- ExpiredExports finds, across tenants, the ready exports whose
-- availability ended: the SECURITY DEFINER function of migration 00041.
-- name: ExpiredExports :many
SELECT tenant_id::uuid AS tenant_id, export_id::uuid AS export_id
FROM expired_data_exports(sqlc.arg(now)::timestamptz, sqlc.arg(max_exports)::int);
