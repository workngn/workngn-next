-- One immutable result per workspace ticket revision. Repeating an
-- identical save must preserve the first owner's attribution and time.
CREATE TABLE hosted.ticket_checklists (
    workspace_id text NOT NULL,
    ticket_id text NOT NULL,
    ticket_version uuid NOT NULL,
    position bigint NOT NULL CHECK (position > 0),
    saved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    saved_by uuid NOT NULL,
    result text NOT NULL CHECK (octet_length(result) BETWEEN 1 AND 131072),
    PRIMARY KEY (workspace_id,ticket_id,position),
    UNIQUE (workspace_id,ticket_id,ticket_version),
    FOREIGN KEY (workspace_id,ticket_id) REFERENCES hosted.tickets(workspace_id,id),
    FOREIGN KEY (workspace_id,saved_by) REFERENCES hosted.assignment_refs(workspace_id,member_id)
);
ALTER TABLE hosted.ticket_checklists ENABLE ROW LEVEL SECURITY;
CREATE POLICY read_checklists ON hosted.ticket_checklists FOR SELECT TO workngn_runtime
    USING (EXISTS (SELECT FROM hosted.resolve_membership(workspace_id)
                   WHERE role IN ('owner','member','viewer')));
GRANT SELECT ON hosted.ticket_checklists TO workngn_runtime;

-- Reconstruct the v1 output from the locked ticket. Even a direct SQL
-- caller cannot supply arbitrary saved text, a different actor or time.
CREATE FUNCTION hosted.save_checklist(space text, ticket text, revision uuid, reviewed text)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    actor uuid;
    content text;
    steps text;
    -- Unicode White_Space as used by strings.TrimSpace in runnerplan.
    trim_chars CONSTANT text := U&'\0009\000A\000B\000C\000D\0020\0085\00A0\1680\2000\2001\2002\2003\2004\2005\2006\2007\2008\2009\200A\2028\2029\202F\205F\3000';
BEGIN
    SELECT ref.member_id INTO actor FROM hosted.resolve_membership(space) m
        JOIN hosted.assignment_refs ref ON ref.workspace_id=space AND ref.user_id=m.user_id
        WHERE m.role='owner';
    IF NOT FOUND THEN RETURN false; END IF;
    SELECT body INTO content FROM hosted.tickets WHERE workspace_id=space AND id=ticket
        AND version=revision FOR UPDATE;
    IF NOT FOUND THEN RETURN false; END IF;

    SELECT string_agg('[ ] ' || btrim(line,trim_chars), E'\n' ORDER BY ordinal)
        INTO steps FROM string_to_table(content,E'\n') WITH ORDINALITY AS parts(line, ordinal)
        WHERE btrim(line,trim_chars)<>'';
    IF steps IS NULL OR reviewed IS DISTINCT FROM
        ('[ ] Confirm the scope of ' || ticket || E' with its author.\n' || steps ||
         E'\n[ ] Record verification evidence and request a second review.') THEN
        RETURN false;
    END IF;
    INSERT INTO hosted.ticket_checklists(workspace_id,ticket_id,ticket_version,position,saved_by,result)
        SELECT space,ticket,revision,coalesce(max(position),0)+1,actor,reviewed
        FROM hosted.ticket_checklists WHERE workspace_id=space AND ticket_id=ticket
        ON CONFLICT (workspace_id,ticket_id,ticket_version) DO NOTHING;
    RETURN EXISTS (SELECT FROM hosted.ticket_checklists WHERE workspace_id=space AND ticket_id=ticket
        AND ticket_version=revision AND result=reviewed);
END $$;
REVOKE ALL ON FUNCTION hosted.save_checklist(text,text,uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.save_checklist(text,text,uuid,text) TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (15);
