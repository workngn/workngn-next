-- Return only the two fields needed for an informed invitation decision.
-- Keep direct access to workspace names, identities and invitations private.
CREATE FUNCTION hosted.preview_invite(workspace text, invitation text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    -- All membership and invitation changes lock the workspace. Acquire a
    -- shared lock only for an invitation addressed to this verified user.
    PERFORM 1 FROM hosted.resolve_session() s
        JOIN hosted.identities i USING (user_id)
        JOIN hosted.invitations v USING (issuer, subject)
        JOIN hosted.workspaces w ON w.id = v.workspace_id
        WHERE v.workspace_id = workspace AND v.id = invitation AND v.status = 'pending'
        FOR SHARE OF w;
    IF NOT FOUND THEN RETURN NULL; END IF;

    -- Recheck after the lock wait. A grant may have changed or expired.
    RETURN (
        SELECT json_build_object('name', w.name, 'role', v.role)::text
        FROM hosted.resolve_session() s
        JOIN hosted.identities i USING (user_id)
        JOIN hosted.invitations v USING (issuer, subject)
        JOIN hosted.workspaces w ON w.id = v.workspace_id
        JOIN hosted.memberships m ON m.workspace_id = v.workspace_id AND m.user_id = v.invited_by
        WHERE v.workspace_id = workspace AND v.id = invitation AND v.status = 'pending'
          AND v.expires_at > clock_timestamp() AND m.active AND m.role = 'owner'
          AND NOT EXISTS (SELECT FROM hosted.memberships current_member
              WHERE current_member.workspace_id = workspace AND current_member.user_id = s.user_id AND current_member.active)
    );
END $$;

REVOKE ALL ON FUNCTION hosted.preview_invite(text,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.preview_invite(text,text) TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (5);
