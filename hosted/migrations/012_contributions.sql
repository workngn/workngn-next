-- Resolve only this session's workspace reference, without paging through
-- the directory or accepting an account selector from the caller.
CREATE FUNCTION hosted.export_self(space text)
RETURNS TABLE (id text, name text)
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT ref.member_id::text,ref.display_name
    FROM hosted.resolve_membership(space) actor
    JOIN hosted.assignment_refs ref ON ref.workspace_id=space AND ref.user_id=actor.user_id
$$;
REVOKE ALL ON FUNCTION hosted.export_self(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.export_self(text) TO workngn_runtime;

CREATE INDEX messages_by_author ON hosted.messages(workspace_id,author_id,channel_id,position);
INSERT INTO hosted.schema_version VALUES (12);
