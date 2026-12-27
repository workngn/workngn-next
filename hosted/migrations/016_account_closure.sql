-- Retain the verified identity binding so signing in cannot recreate a closed account.
ALTER TABLE hosted.users ADD COLUMN closed_at timestamptz;
ALTER TABLE hosted.sessions ADD COLUMN close_ref uuid,
    ADD COLUMN close_before timestamptz, ADD COLUMN close_scope jsonb;

CREATE FUNCTION hosted.require_open_user() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    -- Serialize session issuance against closure. Ordinary membership writes
    -- already hold a session lock and restore runs with the service stopped.
    IF TG_TABLE_NAME='sessions' THEN
        PERFORM FROM hosted.users WHERE id=NEW.user_id AND closed_at IS NULL FOR SHARE;
    ELSE
        PERFORM FROM hosted.users WHERE id=NEW.user_id AND closed_at IS NULL;
    END IF;
    IF NOT FOUND THEN RAISE EXCEPTION 'account unavailable' USING ERRCODE='P1003'; END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER require_open_session BEFORE INSERT OR UPDATE OF active,user_id ON hosted.sessions
    FOR EACH ROW WHEN (NEW.active) EXECUTE FUNCTION hosted.require_open_user();
CREATE TRIGGER require_open_member BEFORE INSERT OR UPDATE OF active,user_id ON hosted.memberships
    FOR EACH ROW WHEN (NEW.active) EXECUTE FUNCTION hosted.require_open_user();

CREATE FUNCTION hosted.closure_scope(actor text) RETURNS jsonb
LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT coalesce(jsonb_agg(jsonb_build_object(
        'id',w.id,'name',w.name,'role',m.role,'period',m.direct_period,
        'blocked',m.role='owner' AND NOT EXISTS (
            SELECT FROM hosted.memberships other WHERE other.workspace_id=w.id
                AND other.user_id<>actor AND other.active AND other.role='owner'
        )) ORDER BY w.id),'[]'::jsonb)
    FROM hosted.memberships m JOIN hosted.workspaces w ON w.id=m.workspace_id
    WHERE m.user_id=actor AND m.active
$$;

CREATE FUNCTION hosted.prepare_closure() RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE actor text; deadline timestamptz; scope jsonb; blockers jsonb; confirmation uuid;
BEGIN
    SELECT user_id,least(expires_at,clock_timestamp()+interval '2 minutes') INTO actor,deadline
        FROM hosted.sessions WHERE id=current_setting('workngn.session',true)
        AND active AND expires_at>clock_timestamp() FOR UPDATE;
    IF NOT FOUND THEN RETURN NULL; END IF;
    scope := hosted.closure_scope(actor);
    SELECT coalesce(jsonb_agg(jsonb_build_object('id',item->>'id','name',item->>'name')),'[]'::jsonb)
        INTO blockers FROM jsonb_array_elements(scope) item WHERE item->>'blocked'='true';
    IF blockers='[]'::jsonb THEN confirmation:=gen_random_uuid(); END IF;
    UPDATE hosted.sessions SET close_ref=confirmation, close_before=deadline,
        close_scope=CASE WHEN confirmation IS NOT NULL THEN scope END
        WHERE id=current_setting('workngn.session');
    RETURN json_build_object('memberships',jsonb_array_length(scope),'blocking',blockers,
        'expiresAt',deadline,'confirmation',confirmation)::text;
END $$;

CREATE FUNCTION hosted.close_account(expected uuid) RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE actor text; reviewed jsonb; scope jsonb; sid text:=current_setting('workngn.session',true);
BEGIN
    SELECT user_id INTO actor FROM hosted.sessions WHERE id=sid AND active
        AND expires_at>clock_timestamp() AND close_ref=expected AND close_before>clock_timestamp();
    IF NOT FOUND THEN RETURN NULL; END IF;

    -- Stop new sign-ins, drain all in-flight actions for this identity, then
    -- serialize with owner changes in deterministic workspace order.
    PERFORM FROM hosted.users WHERE id=actor AND closed_at IS NULL FOR NO KEY UPDATE;
    IF NOT FOUND THEN RETURN NULL; END IF;
    PERFORM FROM hosted.sessions WHERE user_id=actor AND active ORDER BY id FOR UPDATE;
    PERFORM FROM hosted.workspaces w JOIN hosted.memberships m ON m.workspace_id=w.id
        WHERE m.user_id=actor AND m.active ORDER BY w.id FOR UPDATE OF w;
    SELECT close_scope INTO reviewed FROM hosted.sessions WHERE id=sid AND user_id=actor
        AND active AND expires_at>clock_timestamp() AND close_ref=expected AND close_before>clock_timestamp();
    IF reviewed IS NULL THEN RETURN NULL; END IF;
    UPDATE hosted.sessions SET close_ref=NULL, close_before=NULL, close_scope=NULL WHERE id=sid;
    scope:=hosted.closure_scope(actor);
    IF scope IS DISTINCT FROM reviewed OR scope @> '[{"blocked":true}]'::jsonb THEN
        RETURN 'changed';
    END IF;
    UPDATE hosted.users SET closed_at=clock_timestamp() WHERE id=actor;
    UPDATE hosted.sessions SET active=false,close_ref=NULL,close_before=NULL,close_scope=NULL WHERE user_id=actor;
    UPDATE hosted.workspaces SET membership_revision=membership_revision+1
        WHERE id IN (SELECT workspace_id FROM hosted.memberships WHERE user_id=actor AND active);
    UPDATE hosted.memberships SET active=false WHERE user_id=actor AND active;
    UPDATE hosted.assignment_refs SET display_name='' WHERE user_id=actor;
    UPDATE hosted.invitations SET status='revoked' WHERE status='pending'
        AND (invited_by=actor OR (issuer,subject) IN (SELECT issuer,subject FROM hosted.identities WHERE user_id=actor));
    DELETE FROM hosted.invite_requests WHERE user_id=actor;
    RETURN 'closed';
END $$;
REVOKE ALL ON FUNCTION hosted.require_open_user(),hosted.closure_scope(text),
    hosted.prepare_closure(),hosted.close_account(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.prepare_closure(),hosted.close_account(uuid) TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (16);
