-- Mentions are references on shared messages, never grants or delivery jobs.
ALTER TABLE hosted.messages ADD COLUMN mention_ids uuid[] NOT NULL DEFAULT '{}'
    CHECK (cardinality(mention_ids) <= 10);
CREATE INDEX message_mentions ON hosted.messages USING gin (mention_ids)
    WHERE cardinality(mention_ids)>0;

CREATE FUNCTION hosted.post_mentioned_message(space text, channel text, parent text, content text, targets uuid[])
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE created text; matched integer;
BEGIN
    IF targets IS NULL OR cardinality(targets) NOT BETWEEN 1 AND 10 THEN RETURN NULL; END IF;
    -- Hold each recipient through commit. Duplicates and foreign references
    -- cannot produce as many matching memberships as the caller supplied.
    PERFORM 1 FROM hosted.resolve_membership(space) a
        JOIN hosted.memberships m ON m.workspace_id=space AND m.active AND m.user_id<>a.user_id
        JOIN hosted.assignment_refs r ON r.workspace_id=m.workspace_id AND r.user_id=m.user_id
        WHERE a.role IN ('owner','member') AND r.member_id=ANY(targets)
        ORDER BY m.user_id FOR SHARE OF m;
    GET DIAGNOSTICS matched = ROW_COUNT;
    IF matched<>cardinality(targets) THEN RETURN NULL; END IF;
    created := hosted.post_message(space,channel,parent,content);
    IF created IS NULL THEN RETURN NULL; END IF;
    UPDATE hosted.messages SET mention_ids=targets
        WHERE workspace_id=space AND channel_id=channel AND id=created;
    RETURN created;
END $$;
REVOKE ALL ON FUNCTION hosted.post_mentioned_message(text,text,text,text,uuid[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.post_mentioned_message(text,text,text,text,uuid[]) TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (18);
