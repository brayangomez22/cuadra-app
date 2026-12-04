-- name: DeleteChunks :exec
DELETE FROM data_export_chunks WHERE tenant_id = $1 AND export_id = $2;

-- name: InsertChunk :exec
INSERT INTO data_export_chunks (tenant_id, export_id, seq, content) VALUES ($1, $2, $3, $4);

-- name: GetChunk :one
SELECT content FROM data_export_chunks WHERE tenant_id = $1 AND export_id = $2 AND seq = $3;
