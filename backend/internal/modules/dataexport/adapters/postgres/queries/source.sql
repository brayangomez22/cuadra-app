-- TenantTables lists the tables with a tenant_id, and the tenants table,
-- with their columns in order.
-- name: TenantTables :many
SELECT c.relname::text AS table_name,
       array_agg(a.attname::text ORDER BY a.attnum)::text[] AS columns
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p')
  AND (c.relname = 'tenants' OR EXISTS (
      SELECT 1 FROM pg_catalog.pg_attribute t WHERE t.attrelid = c.oid AND t.attname = 'tenant_id' AND NOT t.attisdropped))
GROUP BY c.relname
ORDER BY c.relname;
