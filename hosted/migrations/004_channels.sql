-- IDs are opaque. Positions order one workspace or channel, never all tenants.
CREATE TABLE hosted.channels (
    workspace_id text NOT NULL REFERENCES hosted.workspaces(id),
    id text NOT NULL DEFAULT gen_random_uuid()::text,
    position bigint NOT NULL CHECK (position > 0),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60
        AND name = btrim(name) AND name !~ '[[:cntrl:]]'),
    PRIMARY KEY (workspace_id,id),
    UNIQUE (workspace_id,position)
);
CREATE UNIQUE INDEX channel_names ON hosted.channels (workspace_id, lower(name));

CREATE TABLE hosted.messages (
    workspace_id text NOT NULL,
    channel_id text NOT NULL,
    id text NOT NULL DEFAULT gen_random_uuid()::text,
    position bigint NOT NULL CHECK (position > 0),
    parent_id text,
    author_id text NOT NULL REFERENCES hosted.users(id),
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 16000 AND body ~ '[^[:space:]]'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (workspace_id,channel_id,id),
    UNIQUE (workspace_id,channel_id,position),
    FOREIGN KEY (workspace_id,channel_id) REFERENCES hosted.channels(workspace_id,id),
    FOREIGN KEY (workspace_id,channel_id,parent_id) REFERENCES hosted.messages(workspace_id,channel_id,id)
);

ALTER TABLE hosted.channels ENABLE ROW LEVEL SECURITY;
ALTER TABLE hosted.messages ENABLE ROW LEVEL SECURITY;
CREATE POLICY read_channel ON hosted.channels FOR SELECT TO workngn_runtime
    USING (EXISTS (SELECT FROM hosted.resolve_membership(workspace_id)
                   WHERE role IN ('owner','member','viewer')));
CREATE POLICY read_message ON hosted.messages FOR SELECT TO workngn_runtime
    USING (EXISTS (SELECT FROM hosted.resolve_membership(workspace_id)
                   WHERE role IN ('owner','member','viewer')));
GRANT SELECT ON hosted.channels, hosted.messages TO workngn_runtime;

-- Serialize ordinal allocation through commit so a later page never skips
-- a pending insert with a lower position. Different channels can write in parallel.
CREATE FUNCTION hosted.create_channel(space text, label text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE created text;
BEGIN
    PERFORM 1 FROM hosted.resolve_membership(space) WHERE role='owner';
    IF NOT FOUND THEN RETURN NULL; END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('channels/' || space, 0));
    INSERT INTO hosted.channels (workspace_id,name,position)
        SELECT space,label,coalesce(max(position),0)+1 FROM hosted.channels WHERE workspace_id=space
        ON CONFLICT DO NOTHING RETURNING id INTO created;
    RETURN created;
END $$;

CREATE FUNCTION hosted.post_message(space text, channel text, parent text, content text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE actor text; created text;
BEGIN
    SELECT user_id INTO actor FROM hosted.resolve_membership(space) WHERE role IN ('owner','member');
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

REVOKE ALL ON FUNCTION hosted.create_channel(text,text),
    hosted.post_message(text,text,text,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.create_channel(text,text),
    hosted.post_message(text,text,text,text) TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (4);
