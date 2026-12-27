-- A name belongs to one workspace. It neither identifies a login nor
-- grants membership. Empty names and duplicate names are valid.
ALTER TABLE hosted.assignment_refs ADD COLUMN display_name text NOT NULL DEFAULT ''
    CHECK (char_length(display_name)<=60 AND display_name=btrim(display_name)
        AND display_name !~ '[[:cntrl:]]');

DROP FUNCTION hosted.assignment_choices(text,uuid,integer);
CREATE FUNCTION hosted.member_directory(space text, cursor_id uuid, page_size integer, assignable boolean)
RETURNS TABLE (id text, name text, role text, self boolean)
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT ref.member_id::text,ref.display_name,m.role,m.user_id=actor.user_id
    FROM hosted.resolve_membership(space) actor
    JOIN hosted.memberships m ON m.workspace_id=space
    JOIN hosted.assignment_refs ref ON ref.workspace_id=space AND ref.user_id=m.user_id
    WHERE m.active AND (NOT assignable OR m.role IN ('owner','member'))
      AND (cursor_id IS NULL OR ref.member_id>cursor_id)
    ORDER BY ref.member_id LIMIT greatest(0,least(page_size,100))
$$;

CREATE FUNCTION hosted.set_member_name(space text, expected text, label text)
RETURNS TABLE (id text, name text, role text, self boolean)
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    UPDATE hosted.assignment_refs ref SET display_name=label
    FROM hosted.resolve_membership(space) actor
    WHERE ref.workspace_id=space AND ref.user_id=actor.user_id AND ref.display_name=expected
    RETURNING ref.member_id::text,ref.display_name,actor.role,true
$$;
REVOKE ALL ON FUNCTION hosted.member_directory(text,uuid,integer,boolean),
    hosted.set_member_name(text,text,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.member_directory(text,uuid,integer,boolean),
    hosted.set_member_name(text,text,text) TO workngn_runtime;

-- Migrate previous messages too, including when a recovery has excluded
-- memberships. Expose only the workspace reference in every author field.
INSERT INTO hosted.assignment_refs (workspace_id,user_id)
    SELECT DISTINCT workspace_id,author_id FROM hosted.messages ON CONFLICT DO NOTHING;
ALTER TABLE hosted.messages ADD COLUMN member_ref uuid;
UPDATE hosted.messages m SET member_ref=ref.member_id
    FROM hosted.assignment_refs ref
    WHERE m.workspace_id=ref.workspace_id AND m.author_id=ref.user_id;
ALTER TABLE hosted.messages DROP COLUMN author_id;
ALTER TABLE hosted.messages RENAME COLUMN member_ref TO author_id;
ALTER TABLE hosted.messages
    ALTER COLUMN author_id SET NOT NULL,
    ADD FOREIGN KEY (workspace_id,author_id) REFERENCES hosted.assignment_refs(workspace_id,member_id);

CREATE OR REPLACE FUNCTION hosted.post_message(space text, channel text, parent text, content text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE actor uuid; created text;
BEGIN
    SELECT ref.member_id INTO actor FROM hosted.resolve_membership(space) m
        JOIN hosted.assignment_refs ref ON ref.workspace_id=space AND ref.user_id=m.user_id
        WHERE m.role IN ('owner','member');
    IF NOT FOUND THEN RETURN NULL; END IF;
    PERFORM 1 FROM hosted.channels WHERE workspace_id=space AND id=channel FOR UPDATE;
    IF NOT FOUND THEN RETURN NULL; END IF;
    IF parent <> '' AND NOT EXISTS (
        SELECT FROM hosted.messages WHERE workspace_id=space AND channel_id=channel
        AND id=parent AND parent_id IS NULL
    ) THEN RETURN NULL; END IF;
    INSERT INTO hosted.messages (workspace_id,channel_id,parent_id,author_id,body,position)
        SELECT space,channel,nullif(parent,''),actor,content,coalesce(max(position),0)+1
        FROM hosted.messages WHERE workspace_id=space AND channel_id=channel
        RETURNING id INTO created;
    RETURN created;
END $$;

INSERT INTO hosted.schema_version VALUES (11);
