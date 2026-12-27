-- Only channel messages can be targets. Keep authors local to the workspace.
CREATE TABLE hosted.message_reactions (
    workspace_id text NOT NULL,
    channel_id text NOT NULL,
    message_id text NOT NULL,
    reaction text NOT NULL CHECK (reaction IN ('like','celebrate','eyes')),
    member_id uuid NOT NULL,
    PRIMARY KEY (workspace_id,channel_id,message_id,reaction,member_id),
    FOREIGN KEY (workspace_id,channel_id,message_id) REFERENCES hosted.messages(workspace_id,channel_id,id),
    FOREIGN KEY (workspace_id,member_id) REFERENCES hosted.assignment_refs(workspace_id,member_id)
);

CREATE FUNCTION hosted.set_reaction(space text, channel text, target text, kind text, enabled boolean)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE actor uuid;
BEGIN
    SELECT r.member_id INTO actor FROM hosted.resolve_membership(space) a
        JOIN hosted.assignment_refs r ON r.workspace_id=space AND r.user_id=a.user_id
        WHERE a.role IN ('owner','member');
    IF actor IS NULL OR enabled IS NULL OR kind IS NULL OR kind NOT IN ('like','celebrate','eyes')
        OR NOT EXISTS (SELECT FROM hosted.messages WHERE workspace_id=space AND channel_id=channel AND id=target)
    THEN RETURN false; END IF;
    IF enabled THEN
        INSERT INTO hosted.message_reactions VALUES (space,channel,target,kind,actor) ON CONFLICT DO NOTHING;
    ELSE
        DELETE FROM hosted.message_reactions WHERE workspace_id=space AND channel_id=channel
            AND message_id=target AND reaction=kind AND member_id=actor;
    END IF;
    RETURN true;
END $$;

ALTER TABLE hosted.message_reactions ENABLE ROW LEVEL SECURITY;
CREATE POLICY read_reaction ON hosted.message_reactions FOR SELECT TO workngn_runtime
    USING (EXISTS (SELECT FROM hosted.resolve_membership(workspace_id)
                   WHERE role IN ('owner','member','viewer')));
GRANT SELECT ON hosted.message_reactions TO workngn_runtime;
REVOKE ALL ON FUNCTION hosted.set_reaction(text,text,text,text,boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.set_reaction(text,text,text,text,boolean) TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (19);
