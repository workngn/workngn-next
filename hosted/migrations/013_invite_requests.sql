-- One pending request per account. A workspace reference is only a scope:
-- creating a request must not disclose whether that workspace exists.
CREATE TABLE hosted.invite_requests (
    user_id text PRIMARY KEY REFERENCES hosted.users(id),
    session_id text NOT NULL REFERENCES hosted.sessions(id),
    workspace_id uuid NOT NULL,
    code_digest text NOT NULL UNIQUE CHECK (length(code_digest)=43),
    confirmation uuid NOT NULL DEFAULT gen_random_uuid(),
    expires_at timestamptz NOT NULL
);

CREATE FUNCTION hosted.request_invite(space uuid, digest text)
RETURNS text LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    INSERT INTO hosted.invite_requests(user_id,session_id,workspace_id,code_digest,expires_at)
    SELECT user_id,current_setting('workngn.session'),space,digest,
           least(expires_at,clock_timestamp()+interval '15 minutes')
    FROM hosted.resolve_session()
    ON CONFLICT (user_id) DO UPDATE
        SET session_id=excluded.session_id,workspace_id=excluded.workspace_id,
            code_digest=excluded.code_digest,confirmation=excluded.confirmation,
            expires_at=excluded.expires_at
    RETURNING json_build_object('confirmation',confirmation,'expiresAt',expires_at)::text
$$;

CREATE FUNCTION hosted.revoke_request(space uuid,digest text)
RETURNS text LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    DELETE FROM hosted.invite_requests r USING hosted.resolve_session() actor
    WHERE r.workspace_id=space AND r.code_digest=digest AND r.user_id=actor.user_id
    RETURNING 'revoked'::text
$$;

CREATE FUNCTION hosted.read_request(space uuid,digest text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM FROM hosted.resolve_membership(space::text) WHERE role='owner';
    IF NOT FOUND THEN RETURN NULL; END IF;
    RETURN (
        SELECT json_build_object('confirmation',r.confirmation,'expiresAt',r.expires_at)::text
        FROM hosted.invite_requests r JOIN hosted.sessions s ON s.id=r.session_id AND s.user_id=r.user_id
        WHERE r.workspace_id=space AND r.code_digest=digest AND s.active
          AND s.expires_at>clock_timestamp() AND r.expires_at>clock_timestamp()
          AND NOT EXISTS (SELECT FROM hosted.memberships m
              WHERE m.workspace_id=space::text AND m.user_id=r.user_id AND m.active)
        FOR SHARE OF r,s
    );
END $$;

CREATE FUNCTION hosted.confirm_request(space uuid,digest text,reference uuid,permission text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE provider text; recipient text; invitation text; deadline timestamptz;
BEGIN
    -- Keep workspace-before-request order for competing owners. Consume
    -- the request only together with a normal recipient-bound invitation.
    IF hosted.lock_owner(space::text) IS NULL THEN RETURN NULL; END IF;
    SELECT i.issuer,i.subject,least(s.expires_at,r.expires_at) INTO provider,recipient,deadline
        FROM hosted.invite_requests r
        JOIN hosted.sessions s ON s.id=r.session_id AND s.user_id=r.user_id
        JOIN hosted.identities i ON i.user_id=r.user_id
        WHERE r.workspace_id=space AND r.code_digest=digest AND r.confirmation=reference AND s.active
        FOR UPDATE OF r FOR SHARE OF s,i;
    IF NOT FOUND OR deadline<=clock_timestamp() THEN RETURN NULL; END IF;
    invitation := hosted.invite(space::text,provider,recipient,permission);
    IF invitation IS NULL THEN RETURN NULL; END IF;
    DELETE FROM hosted.invite_requests WHERE code_digest=digest AND expires_at>clock_timestamp();
    IF NOT FOUND THEN RAISE EXCEPTION 'request expired'; END IF;
    RETURN invitation;
END $$;

REVOKE ALL ON FUNCTION hosted.request_invite(uuid,text),hosted.revoke_request(uuid,text),
    hosted.read_request(uuid,text),hosted.confirm_request(uuid,text,uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.request_invite(uuid,text),hosted.revoke_request(uuid,text),
    hosted.read_request(uuid,text),hosted.confirm_request(uuid,text,uuid,text) TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (13);
