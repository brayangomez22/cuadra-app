-- Data export and account closure (T49).
--
-- An owner asks for an export of all the tenant's data: a background job
-- writes its ZIP in parts (data_export_chunks), since a ZIP with the
-- electronic documents can outgrow one bytea, and a daily job deletes the
-- parts of the exports that expired.
--
-- An owner can close the account: the tenant becomes 'closing' (only the
-- owner can still enter) and, once its grace period is over, a daily job
-- deletes it with every row with its tenant_id, electronic documents
-- included (the merchant must keep them: the export hands them over
-- before). The deletion is recorded in tenant_purges, which has no
-- tenant_id so the deletion itself leaves it, and keeps no name or NIT.
--
-- Like purge_demo_tenant (00027), the functions run as demo_purge, the role
-- that may delete every business table. No data moves.

-- +goose Up
ALTER TABLE tenants DROP CONSTRAINT tenants_status_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_status_check CHECK (status IN ('active', 'suspended', 'closing'));
ALTER TABLE tenants
    ADD COLUMN closure_requested_at timestamptz,
    ADD COLUMN closure_requested_by uuid,
    ADD COLUMN purge_after          timestamptz,
    ADD CONSTRAINT tenants_closure_check CHECK (
        (status = 'closing') = (closure_requested_at IS NOT NULL AND closure_requested_by IS NOT NULL AND purge_after IS NOT NULL)
        AND (status = 'closing' OR (closure_requested_at IS NULL AND closure_requested_by IS NULL AND purge_after IS NULL))
    );

CREATE TABLE data_exports (
    tenant_id    uuid        NOT NULL REFERENCES tenants (id),
    id           uuid        NOT NULL,
    requested_by uuid        NOT NULL REFERENCES users (id),
    status       text        NOT NULL CHECK (status IN ('pending', 'ready', 'failed', 'expired')),
    requested_at timestamptz NOT NULL,
    finished_at  timestamptz,
    expires_at   timestamptz,
    size         bigint      NOT NULL DEFAULT 0 CHECK (size >= 0),
    failure      text        NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, id)
);

-- One export generated at a time per tenant.
CREATE UNIQUE INDEX data_exports_one_pending_idx ON data_exports (tenant_id) WHERE status = 'pending';
CREATE INDEX data_exports_expiry_idx ON data_exports (expires_at) WHERE status = 'ready';

CREATE TABLE data_export_chunks (
    tenant_id uuid    NOT NULL,
    export_id uuid    NOT NULL,
    seq       integer NOT NULL CHECK (seq >= 0),
    content   bytea   NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 16777216),
    PRIMARY KEY (tenant_id, export_id, seq),
    CONSTRAINT data_export_chunks_export_fkey FOREIGN KEY (tenant_id, export_id) REFERENCES data_exports (tenant_id, id)
);

ALTER TABLE data_exports ENABLE ROW LEVEL SECURITY;
ALTER TABLE data_exports FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON data_exports
    USING (tenant_id = current_tenant_id())
    WITH CHECK (tenant_id = current_tenant_id());
ALTER TABLE data_export_chunks ENABLE ROW LEVEL SECURITY;
ALTER TABLE data_export_chunks FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON data_export_chunks
    USING (tenant_id = current_tenant_id())
    WITH CHECK (tenant_id = current_tenant_id());

-- The record of each deleted tenant. Nobody but the purge writes it, and
-- the app never reads it: it is for the team (and for the account holder's
-- requests under Ley 1581).
CREATE TABLE tenant_purges (
    purged_tenant_id     uuid        PRIMARY KEY,
    closure_requested_by uuid        NOT NULL,
    closure_requested_at timestamptz NOT NULL,
    purged_at            timestamptz NOT NULL,
    rows_deleted         jsonb       NOT NULL
);
REVOKE ALL ON tenant_purges FROM app_user;
REVOKE ALL ON tenant_purges FROM demo_purge;
GRANT INSERT ON tenant_purges TO demo_purge;

-- Finding what to purge crosses tenants (the daily jobs run with none):
-- these policies let demo_purge see the closing tenants and the ready
-- exports, and nothing else. They add rows to SELECT only: deleting still
-- goes through tenant_isolation.
CREATE POLICY closing_lookup ON tenants
    FOR SELECT TO demo_purge
    USING (status = 'closing');
CREATE POLICY expiry_lookup ON data_exports
    FOR SELECT TO demo_purge
    USING (status = 'ready');

CREATE FUNCTION due_tenant_closures(p_now timestamptz, p_limit integer)
    RETURNS SETOF uuid
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
    AS $$
        SELECT t.id FROM public.tenants t
        WHERE t.status = 'closing' AND t.purge_after <= p_now
        ORDER BY t.purge_after, t.id
        LIMIT p_limit
    $$;

CREATE FUNCTION expired_data_exports(p_now timestamptz, p_limit integer)
    RETURNS TABLE (tenant_id uuid, export_id uuid)
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
    AS $$
        SELECT e.tenant_id, e.id FROM public.data_exports e
        WHERE e.status = 'ready' AND e.expires_at <= p_now
        ORDER BY e.expires_at, e.id
        LIMIT p_limit
    $$;

-- Deletes a closing tenant whose grace period ended at p_now, with every
-- row with its tenant_id, in an order the foreign keys accept (as
-- purge_demo_tenant: each pass deletes the tables nothing left references,
-- so a new table needs no change here), and records the deletion. Returns
-- 'purged', 'not_found' or 'not_due' (and then deletes nothing).
-- +goose StatementBegin
CREATE FUNCTION purge_closed_tenant(p_tenant uuid, p_now timestamptz)
    RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
    AS $$
DECLARE
    v_status       text;
    v_purge_after  timestamptz;
    v_requested_by uuid;
    v_requested_at timestamptz;
    v_pending      text[];
    v_left         text[];
    v_table        text;
    v_progress     boolean;
    v_count        bigint;
    v_counts       jsonb := '{}';
BEGIN
    PERFORM set_config('app.tenant_id', p_tenant::text, true);
    SELECT t.status, t.purge_after, t.closure_requested_by, t.closure_requested_at
        INTO v_status, v_purge_after, v_requested_by, v_requested_at
    FROM public.tenants t WHERE t.id = p_tenant;
    IF NOT FOUND THEN
        RETURN 'not_found';
    END IF;
    IF v_status <> 'closing' OR v_purge_after > p_now THEN
        RETURN 'not_due';
    END IF;

    SELECT array_agg(c.relname::text ORDER BY c.relname) INTO v_pending
    FROM pg_class c
    JOIN pg_namespace n ON n.oid = c.relnamespace
    JOIN pg_attribute a ON a.attrelid = c.oid
    WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p') AND a.attname = 'tenant_id' AND NOT a.attisdropped;

    LOOP
        v_left := '{}';
        v_progress := false;
        FOREACH v_table IN ARRAY v_pending LOOP
            BEGIN
                EXECUTE format('DELETE FROM public.%I WHERE tenant_id = $1', v_table) USING p_tenant;
                GET DIAGNOSTICS v_count = ROW_COUNT;
                IF v_count > 0 THEN
                    v_counts := v_counts || jsonb_build_object(v_table, v_count);
                END IF;
                v_progress := true;
            EXCEPTION WHEN foreign_key_violation THEN
                v_left := v_left || v_table;
            END;
        END LOOP;
        EXIT WHEN cardinality(v_left) = 0;
        IF NOT v_progress THEN
            RAISE EXCEPTION 'purge_closed_tenant: cannot delete the rows of %', v_left;
        END IF;
        v_pending := v_left;
    END LOOP;

    DELETE FROM public.tenants WHERE id = p_tenant;
    INSERT INTO public.tenant_purges (purged_tenant_id, closure_requested_by, closure_requested_at, purged_at, rows_deleted)
    VALUES (p_tenant, v_requested_by, v_requested_at, p_now, v_counts);
    RETURN 'purged';
END
$$;
-- +goose StatementEnd

-- A new owner needs CREATE on the schema, which 00001 took from PUBLIC.
GRANT CREATE ON SCHEMA public TO demo_purge;
ALTER FUNCTION due_tenant_closures(timestamptz, integer) OWNER TO demo_purge;
ALTER FUNCTION expired_data_exports(timestamptz, integer) OWNER TO demo_purge;
ALTER FUNCTION purge_closed_tenant(uuid, timestamptz) OWNER TO demo_purge;
REVOKE CREATE ON SCHEMA public FROM demo_purge;
REVOKE ALL ON FUNCTION due_tenant_closures(timestamptz, integer) FROM PUBLIC;
REVOKE ALL ON FUNCTION expired_data_exports(timestamptz, integer) FROM PUBLIC;
REVOKE ALL ON FUNCTION purge_closed_tenant(uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION due_tenant_closures(timestamptz, integer) TO app_user;
GRANT EXECUTE ON FUNCTION expired_data_exports(timestamptz, integer) TO app_user;
GRANT EXECUTE ON FUNCTION purge_closed_tenant(uuid, timestamptz) TO app_user;

-- +goose Down
-- A closing tenant cannot go back to a status the old constraint knows:
-- the down migration fails rather than reopening it silently.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM tenants WHERE status = 'closing') THEN
        RAISE EXCEPTION 'tenants are closing: cancel their closure before migrating down';
    END IF;
END
$$;
-- +goose StatementEnd
DROP FUNCTION purge_closed_tenant(uuid, timestamptz);
DROP FUNCTION expired_data_exports(timestamptz, integer);
DROP FUNCTION due_tenant_closures(timestamptz, integer);
DROP POLICY expiry_lookup ON data_exports;
DROP POLICY closing_lookup ON tenants;
DROP TABLE tenant_purges;
DROP TABLE data_export_chunks;
DROP TABLE data_exports;
ALTER TABLE tenants DROP CONSTRAINT tenants_closure_check;
ALTER TABLE tenants DROP COLUMN purge_after, DROP COLUMN closure_requested_by, DROP COLUMN closure_requested_at;
ALTER TABLE tenants DROP CONSTRAINT tenants_status_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_status_check CHECK (status IN ('active', 'suspended'));
