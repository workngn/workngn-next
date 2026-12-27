ALTER TABLE hosted.workspaces ADD COLUMN membership_revision bigint NOT NULL DEFAULT 0;

CREATE TABLE hosted.invitations (
    workspace_id text NOT NULL REFERENCES hosted.workspaces(id),
    id text NOT NULL DEFAULT gen_random_uuid()::text,
    issuer text NOT NULL CHECK (issuer <> ''),
    subject text NOT NULL CHECK (subject <> ''),
    role text NOT NULL CHECK (role IN ('member','viewer')),
    invited_by text NOT NULL,
    FOREIGN KEY (workspace_id,invited_by) REFERENCES hosted.memberships(workspace_id,user_id),
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp() + interval '7 days',
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','accepted','revoked')),
    PRIMARY KEY (workspace_id,id)
);

CREATE UNIQUE INDEX invitation_recipient ON hosted.invitations (workspace_id,issuer,subject)
    WHERE status = 'pending';

-- Serialize membership decisions before locking any membership rows. A second
-- owner losing access while waiting must not complete a stale operation.
CREATE FUNCTION hosted.lock_owner(workspace text)
RETURNS text LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
DECLARE actor text;
BEGIN
    UPDATE hosted.workspaces SET membership_revision = membership_revision + 1
        WHERE id = workspace AND EXISTS (
            SELECT FROM hosted.resolve_session() s JOIN hosted.memberships m USING (user_id)
            WHERE m.workspace_id = workspace AND m.active AND m.role = 'owner'
        );
    IF NOT FOUND THEN RETURN NULL; END IF;
    SELECT user_id INTO actor FROM hosted.resolve_membership(workspace) WHERE role = 'owner';
    RETURN actor;
END $$;

CREATE FUNCTION hosted.invite(workspace text, provider text, recipient text, permission text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE actor text; invitation text;
BEGIN
    actor := hosted.lock_owner(workspace);
    IF actor IS NULL OR permission NOT IN ('member','viewer') OR EXISTS (
        SELECT FROM hosted.identities i JOIN hosted.memberships m USING (user_id)
        WHERE i.issuer = provider AND i.subject = recipient AND m.workspace_id = workspace AND m.active
    ) THEN RETURN NULL; END IF;
    UPDATE hosted.invitations SET status = 'revoked'
        WHERE workspace_id = workspace AND issuer = provider AND subject = recipient AND status = 'pending';
    INSERT INTO hosted.invitations (workspace_id,issuer,subject,role,invited_by)
        VALUES (workspace,provider,recipient,permission,actor) RETURNING id INTO invitation;
    RETURN invitation;
END $$;

CREATE FUNCTION hosted.revoke_invite(workspace text, invitation text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF hosted.lock_owner(workspace) IS NULL THEN RETURN NULL; END IF;
    UPDATE hosted.invitations SET status = 'revoked'
        WHERE workspace_id = workspace AND id = invitation AND status = 'pending';
    IF FOUND THEN RETURN invitation; END IF;
    RETURN NULL;
END $$;

CREATE FUNCTION hosted.accept_invite(workspace text, invitation text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE recipient text; permission text;
BEGIN
    SELECT i.user_id INTO recipient FROM hosted.resolve_session() s
        JOIN hosted.identities i USING (user_id)
        JOIN hosted.invitations v USING (issuer,subject)
        WHERE v.workspace_id = workspace AND v.id = invitation AND v.status = 'pending';
    IF NOT FOUND THEN RETURN NULL; END IF;

    UPDATE hosted.workspaces SET membership_revision = membership_revision + 1 WHERE id = workspace;
    -- Recheck the grant and the recipient after any workspace lock wait.
    SELECT v.role INTO permission FROM hosted.invitations v
        JOIN hosted.memberships m ON m.workspace_id = v.workspace_id AND m.user_id = v.invited_by
        WHERE v.workspace_id = workspace AND v.id = invitation AND v.status = 'pending'
          AND m.active AND m.role = 'owner'
        FOR UPDATE OF v FOR SHARE OF m;
    IF NOT FOUND THEN RETURN NULL; END IF;
    IF EXISTS (SELECT FROM hosted.memberships
               WHERE workspace_id = workspace AND user_id = recipient AND active) THEN RETURN NULL; END IF;
    UPDATE hosted.invitations SET status = 'accepted'
        WHERE workspace_id = workspace AND id = invitation AND status = 'pending'
          AND expires_at > clock_timestamp()
          AND EXISTS (SELECT FROM hosted.resolve_session() WHERE user_id = recipient);
    IF NOT FOUND THEN RETURN NULL; END IF;
    INSERT INTO hosted.memberships VALUES (workspace,recipient,permission,true)
        ON CONFLICT (workspace_id,user_id) DO UPDATE SET role = EXCLUDED.role, active = true;
    RETURN invitation;
END $$;

CREATE FUNCTION hosted.change_member(workspace text, provider text, recipient text, permission text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE target text;
BEGIN
    IF hosted.lock_owner(workspace) IS NULL OR
       (permission IS NOT NULL AND permission NOT IN ('owner','member','viewer'))
        THEN RETURN NULL; END IF;
    SELECT i.user_id INTO target FROM hosted.identities i JOIN hosted.memberships m USING (user_id)
        WHERE i.issuer = provider AND i.subject = recipient AND m.workspace_id = workspace AND m.active
        FOR UPDATE OF m;
    IF NOT FOUND THEN RETURN NULL; END IF;

    -- NULL removes access. An owner can step down only after promoting a successor.
    IF permission IS DISTINCT FROM 'owner' THEN
        IF NOT EXISTS (SELECT FROM hosted.memberships
            WHERE workspace_id = workspace AND user_id <> target AND active AND role = 'owner')
            THEN RETURN NULL; END IF;
        UPDATE hosted.invitations SET status = 'revoked'
            WHERE workspace_id = workspace AND invited_by = target AND status = 'pending';
    END IF;
    UPDATE hosted.memberships SET role = coalesce(permission,role), active = (permission IS NOT NULL)
        WHERE workspace_id = workspace AND user_id = target;
    RETURN target;
END $$;

REVOKE ALL ON FUNCTION hosted.lock_owner(text), hosted.invite(text,text,text,text),
    hosted.revoke_invite(text,text), hosted.accept_invite(text,text),
    hosted.change_member(text,text,text,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.invite(text,text,text,text),
    hosted.revoke_invite(text,text), hosted.accept_invite(text,text),
    hosted.change_member(text,text,text,text) TO workngn_runtime;

INSERT INTO hosted.schema_version VALUES (3);
