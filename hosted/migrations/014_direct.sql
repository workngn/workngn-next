-- A membership reference can survive a removal. A private conversation
-- additionally requires both uninterrupted membership periods.
ALTER TABLE hosted.memberships ADD COLUMN direct_period uuid NOT NULL DEFAULT gen_random_uuid();
CREATE FUNCTION hosted.rotate_direct_period() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    NEW.direct_period := gen_random_uuid();
    RETURN NEW;
END $$;
CREATE TRIGGER rotate_direct_period BEFORE UPDATE OF active ON hosted.memberships
    FOR EACH ROW WHEN (OLD.active IS DISTINCT FROM NEW.active)
    EXECUTE FUNCTION hosted.rotate_direct_period();

-- Private records have no channel, ticket or runtime table grants.
CREATE TABLE hosted.direct_pairs (
    workspace_id text NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    position bigint NOT NULL CHECK (position>0),
    first_id uuid NOT NULL,
    second_id uuid NOT NULL,
    first_period uuid NOT NULL,
    second_period uuid NOT NULL,
    CHECK (first_id<second_id),
    PRIMARY KEY (workspace_id,id),
    UNIQUE (workspace_id,position),
    UNIQUE (workspace_id,first_id,second_id,first_period,second_period),
    FOREIGN KEY (workspace_id,first_id) REFERENCES hosted.assignment_refs(workspace_id,member_id),
    FOREIGN KEY (workspace_id,second_id) REFERENCES hosted.assignment_refs(workspace_id,member_id)
);

CREATE TABLE hosted.direct_posts (
    workspace_id text NOT NULL,
    pair_id uuid NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    position bigint NOT NULL CHECK (position>0),
    from_first boolean NOT NULL,
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 16000 AND body ~ '[^[:space:]]'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (workspace_id,pair_id,id),
    UNIQUE (workspace_id,pair_id,position),
    FOREIGN KEY (workspace_id,pair_id) REFERENCES hosted.direct_pairs(workspace_id,id)
);

-- Called only by the restricted functions below. Lock both current grants
-- through commit. An owner has exactly the same read scope as a member.
CREATE FUNCTION hosted.direct_access(space text, target uuid, cursor_pos bigint, page_size integer)
RETURNS TABLE (pair uuid, pos bigint, first_id uuid, second_id uuid, me uuid, peer uuid, writable boolean)
LANGUAGE sql SET search_path = pg_catalog, pg_temp AS $$
    SELECT p.id,p.position,p.first_id,p.second_id,a.member_id,b.member_id,
           m.role<>'viewer' AND n.role<>'viewer'
    FROM hosted.resolve_session() actor
    JOIN hosted.assignment_refs a ON a.workspace_id=space AND a.user_id=actor.user_id
    JOIN hosted.direct_pairs p ON p.workspace_id=space AND a.member_id IN (p.first_id,p.second_id)
    JOIN hosted.assignment_refs b ON b.workspace_id=space AND b.member_id=
        CASE WHEN p.first_id=a.member_id THEN p.second_id ELSE p.first_id END
    JOIN hosted.memberships m ON m.workspace_id=space AND m.user_id=a.user_id AND m.active
        AND m.direct_period=CASE WHEN p.first_id=a.member_id THEN p.first_period ELSE p.second_period END
    JOIN hosted.memberships n ON n.workspace_id=space AND n.user_id=b.user_id AND n.active
        AND n.direct_period=CASE WHEN p.first_id=b.member_id THEN p.first_period ELSE p.second_period END
    WHERE (target IS NULL OR p.id=target) AND p.position>cursor_pos
    ORDER BY p.position LIMIT greatest(0,least(page_size,100))
    FOR SHARE OF m,n
$$;

CREATE FUNCTION hosted.open_direct(space text, recipient uuid)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE me uuid; mine uuid; theirs uuid; conversation uuid;
BEGIN
    SELECT a.member_id,m.direct_period,n.direct_period INTO me,mine,theirs
    FROM hosted.resolve_session() actor
    JOIN hosted.assignment_refs a ON a.workspace_id=space AND a.user_id=actor.user_id
    JOIN hosted.memberships m ON m.workspace_id=space AND m.user_id=a.user_id
    JOIN hosted.assignment_refs b ON b.workspace_id=space AND b.member_id=recipient
    JOIN hosted.memberships n ON n.workspace_id=space AND n.user_id=b.user_id
    WHERE m.active AND n.active AND m.role IN ('owner','member') AND n.role IN ('owner','member')
      AND a.member_id<>recipient
    FOR SHARE OF m,n;
    IF NOT FOUND THEN RETURN NULL; END IF;

    -- Serialize pair creation through commit so paging cannot skip a
    -- concurrent open, including a request from the other participant.
    PERFORM pg_advisory_xact_lock(hashtextextended('direct/' || space, 0));
    SELECT id INTO conversation FROM hosted.direct_pairs
        WHERE workspace_id=space AND first_id=least(me,recipient) AND second_id=greatest(me,recipient)
          AND first_period=CASE WHEN me<recipient THEN mine ELSE theirs END
          AND second_period=CASE WHEN me<recipient THEN theirs ELSE mine END;
    IF NOT FOUND THEN
        INSERT INTO hosted.direct_pairs(workspace_id,position,first_id,second_id,first_period,second_period)
            SELECT space,coalesce(max(position),0)+1,least(me,recipient),greatest(me,recipient),
                   CASE WHEN me<recipient THEN mine ELSE theirs END,
                   CASE WHEN me<recipient THEN theirs ELSE mine END
            FROM hosted.direct_pairs WHERE workspace_id=space
            RETURNING id INTO conversation;
    END IF;
    RETURN json_build_object('id',conversation,'memberID',recipient)::text;
END $$;

CREATE FUNCTION hosted.list_direct(space text, cursor_id uuid, page_size integer)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE cursor_pos bigint := 0;
BEGIN
    PERFORM FROM hosted.resolve_membership(space);
    IF NOT FOUND THEN RETURN NULL; END IF;
    IF cursor_id IS NOT NULL THEN
        SELECT pos INTO cursor_pos FROM hosted.direct_access(space,cursor_id,0,1);
        IF NOT FOUND THEN RETURN NULL; END IF;
    END IF;
    RETURN (SELECT coalesce(json_agg(json_build_object('id',pair,'memberID',peer) ORDER BY pos),'[]')::text
        FROM hosted.direct_access(space,NULL,cursor_pos,page_size));
END $$;

CREATE FUNCTION hosted.send_direct(space text, target uuid, content text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE access record; result text;
BEGIN
    SELECT * INTO access FROM hosted.direct_access(space,target,0,1) WHERE writable;
    IF NOT FOUND THEN RETURN NULL; END IF;
    PERFORM FROM hosted.direct_pairs WHERE workspace_id=space AND id=target FOR UPDATE;
    INSERT INTO hosted.direct_posts(workspace_id,pair_id,position,from_first,body)
        SELECT space,target,coalesce(max(position),0)+1,access.me=access.first_id,content
        FROM hosted.direct_posts WHERE workspace_id=space AND pair_id=target
        RETURNING json_build_object('id',id,'authorID',access.me,'body',body,'createdAt',created_at)::text INTO result;
    RETURN result;
END $$;

CREATE FUNCTION hosted.read_direct(space text,target uuid,cursor_id uuid,page_size integer)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE access record; cursor_pos bigint := 0;
BEGIN
    SELECT * INTO access FROM hosted.direct_access(space,target,0,1);
    IF NOT FOUND THEN RETURN NULL; END IF;
    IF cursor_id IS NOT NULL THEN
        SELECT position INTO cursor_pos FROM hosted.direct_posts
            WHERE workspace_id=space AND pair_id=target AND id=cursor_id;
        IF NOT FOUND THEN RETURN NULL; END IF;
    END IF;
    RETURN (SELECT coalesce(json_agg(json_build_object('id',id,
            'authorID',CASE WHEN from_first THEN access.first_id ELSE access.second_id END,
            'body',body,'createdAt',created_at) ORDER BY position),'[]')::text
        FROM (SELECT * FROM hosted.direct_posts WHERE workspace_id=space AND pair_id=target AND position>cursor_pos
              ORDER BY position LIMIT greatest(0,least(page_size,100))) posts);
END $$;

REVOKE ALL ON FUNCTION hosted.rotate_direct_period(),hosted.direct_access(text,uuid,bigint,integer),
    hosted.open_direct(text,uuid),hosted.list_direct(text,uuid,integer),
    hosted.send_direct(text,uuid,text),hosted.read_direct(text,uuid,uuid,integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.open_direct(text,uuid),hosted.list_direct(text,uuid,integer),
    hosted.send_direct(text,uuid,text),hosted.read_direct(text,uuid,uuid,integer) TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (14);
