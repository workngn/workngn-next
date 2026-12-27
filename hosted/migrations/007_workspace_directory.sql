-- A verified session may see its own active memberships only. No direct table
-- privileges or user identifier arguments are needed by the runtime role.
CREATE FUNCTION hosted.list_workspaces()
RETURNS text LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT (
        SELECT coalesce(json_agg(json_build_object('id', d.id, 'name', d.name, 'role', d.role)
            ORDER BY d.name COLLATE "C", d.id COLLATE "C"), '[]'::json)::text
        FROM (
            SELECT w.id, w.name, m.role
            FROM hosted.memberships m JOIN hosted.workspaces w ON w.id = m.workspace_id
            WHERE m.user_id = s.user_id AND m.active
            ORDER BY w.id
            FOR SHARE OF m
        ) d
    ) FROM hosted.resolve_session() s
$$;

REVOKE ALL ON FUNCTION hosted.list_workspaces() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.list_workspaces() TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (7);
