-- Cluster administrators provision separate workngn_runtime and
-- workngn_identity group roles before applying this migration.
-- Legacy session IDs predate the protected browser exchange.
UPDATE hosted.sessions SET active = false;
ALTER TABLE hosted.workspaces ADD COLUMN name text NOT NULL DEFAULT 'Workspace'
    CHECK (char_length(btrim(name)) BETWEEN 1 AND 120);

CREATE TABLE hosted.identities (
    issuer text NOT NULL CHECK (issuer <> ''),
    subject text NOT NULL CHECK (subject <> ''),
    user_id text NOT NULL UNIQUE REFERENCES hosted.users(id),
    PRIMARY KEY (issuer, subject)
);

-- The identity service verifies the assertion before calling this function.
-- Only a digest of the new session is passed to the database.
CREATE FUNCTION hosted.issue(provider text, subject_id text, ref text)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER
SET search_path = pg_catalog, pg_temp AS $$
DECLARE uid text;
BEGIN
    -- Serialize first sign-ins for one issuer and subject. Any lock collision
    -- only queues unrelated requests. The exact pair still selects the user.
    PERFORM pg_advisory_xact_lock(hashtextextended(provider || '/' || subject_id, 0));
    SELECT user_id INTO uid FROM hosted.identities
        WHERE issuer = provider AND subject = subject_id;
    IF NOT FOUND THEN
        uid := gen_random_uuid()::text;
        INSERT INTO hosted.users VALUES (uid);
        INSERT INTO hosted.identities VALUES (provider, subject_id, uid);
    END IF;
    INSERT INTO hosted.sessions VALUES (ref, uid, clock_timestamp() + interval '1 hour', true);
END $$;

CREATE FUNCTION hosted.resolve_session()
RETURNS TABLE (user_id text, expires_at timestamptz)
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT user_id, expires_at FROM hosted.sessions
        WHERE id = current_setting('workngn.session', true)
          AND active AND expires_at > clock_timestamp()
        FOR SHARE
$$;

CREATE FUNCTION hosted.resolve_membership(workspace text)
RETURNS TABLE (user_id text, role text)
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT m.user_id, m.role FROM hosted.resolve_session() s
        JOIN hosted.memberships m ON s.user_id = m.user_id
        WHERE m.workspace_id = workspace AND m.active
        FOR SHARE OF m
$$;

CREATE FUNCTION hosted.revoke_session()
RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    WITH revoked AS (
        UPDATE hosted.sessions SET active = false
            WHERE id = current_setting('workngn.session', true) AND active
            RETURNING id
    )
    SELECT EXISTS (SELECT FROM revoked)
$$;

CREATE FUNCTION hosted.create_workspace(display_name text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE uid text; workspace text;
BEGIN
    SELECT user_id INTO uid FROM hosted.resolve_session();
    IF NOT FOUND THEN RETURN NULL; END IF;
    workspace := gen_random_uuid()::text;
    INSERT INTO hosted.workspaces (id,name) VALUES (workspace,display_name);
    INSERT INTO hosted.memberships VALUES (workspace,uid,'owner',true);
    RETURN workspace;
END $$;

REVOKE ALL ON ALL FUNCTIONS IN SCHEMA hosted FROM PUBLIC;
GRANT USAGE ON SCHEMA hosted TO workngn_identity, workngn_runtime;
GRANT EXECUTE ON FUNCTION hosted.issue(text,text,text) TO workngn_identity;
GRANT EXECUTE ON FUNCTION hosted.resolve_session(), hosted.resolve_membership(text),
    hosted.create_workspace(text), hosted.revoke_session() TO workngn_runtime;

ALTER TABLE hosted.tickets ENABLE ROW LEVEL SECURITY;
CREATE POLICY read_ticket ON hosted.tickets FOR SELECT TO workngn_runtime
    USING (EXISTS (SELECT FROM hosted.resolve_membership(workspace_id)
                   WHERE role IN ('owner','member','viewer')));
CREATE POLICY create_ticket ON hosted.tickets FOR INSERT TO workngn_runtime
    WITH CHECK (EXISTS (SELECT FROM hosted.resolve_membership(workspace_id)
                        WHERE role IN ('owner','member')));
CREATE POLICY edit_ticket ON hosted.tickets FOR UPDATE TO workngn_runtime
    USING (EXISTS (SELECT FROM hosted.resolve_membership(workspace_id)
                   WHERE role IN ('owner','member')));
GRANT SELECT, INSERT, UPDATE (body) ON hosted.tickets TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (2);
