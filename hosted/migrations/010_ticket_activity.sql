-- Assignment references are local to each workspace, even for a user
-- belonging to two teams. Never publish the sign-in subject or issuer.
-- Recovery excludes all access grants. Keep opaque references separately
-- so old assignments survive a restore without granting membership.
CREATE TABLE hosted.assignment_refs (
    workspace_id text NOT NULL REFERENCES hosted.workspaces(id),
    user_id text NOT NULL REFERENCES hosted.users(id),
    member_id uuid NOT NULL DEFAULT gen_random_uuid(),
    PRIMARY KEY (workspace_id,user_id),
    UNIQUE (workspace_id,member_id)
);
INSERT INTO hosted.assignment_refs (workspace_id,user_id)
    SELECT workspace_id,user_id FROM hosted.memberships;

CREATE FUNCTION hosted.assignment_ref() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    INSERT INTO hosted.assignment_refs (workspace_id,user_id) VALUES (NEW.workspace_id,NEW.user_id)
        ON CONFLICT (workspace_id,user_id) DO NOTHING;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION hosted.assignment_ref() FROM PUBLIC;
CREATE TRIGGER assignment_ref AFTER INSERT ON hosted.memberships
    FOR EACH ROW EXECUTE FUNCTION hosted.assignment_ref();

CREATE FUNCTION hosted.assignment_choices(space text, cursor_id uuid, page_size integer)
RETURNS TABLE (id text, role text, self boolean)
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT ref.member_id::text,m.role,m.user_id=actor.user_id
    FROM hosted.resolve_membership(space) actor
    JOIN hosted.memberships m ON m.workspace_id=space
    JOIN hosted.assignment_refs ref ON ref.workspace_id=space AND ref.user_id=m.user_id
    WHERE m.active AND m.role IN ('owner','member')
      AND (cursor_id IS NULL OR ref.member_id>cursor_id)
    ORDER BY ref.member_id LIMIT greatest(0,least(page_size,100))
$$;
REVOKE ALL ON FUNCTION hosted.assignment_choices(text,uuid,integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.assignment_choices(text,uuid,integer) TO workngn_runtime;

ALTER TABLE hosted.tickets
    ADD COLUMN status text NOT NULL DEFAULT 'backlog' CHECK (status IN ('backlog','in_progress','review','done')),
    ADD COLUMN priority text NOT NULL DEFAULT 'normal' CHECK (priority IN ('low','normal','high','urgent')),
    ADD COLUMN assignee_id uuid,
    ADD FOREIGN KEY (workspace_id,assignee_id) REFERENCES hosted.assignment_refs(workspace_id,member_id);
GRANT UPDATE (status,priority,assignee_id) ON hosted.tickets TO workngn_runtime;

-- Keep past assignments visible after removal. Reassignment requires a
-- currently active writer, locked through commit to serialize removal.
CREATE FUNCTION hosted.check_assignment() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF NEW.assignee_id IS NOT NULL AND NEW.assignee_id IS DISTINCT FROM OLD.assignee_id THEN
        PERFORM FROM hosted.memberships m JOIN hosted.assignment_refs USING (workspace_id,user_id)
        WHERE workspace_id=NEW.workspace_id AND member_id=NEW.assignee_id
          AND active AND role IN ('owner','member') FOR SHARE OF m;
        IF NOT FOUND THEN RAISE EXCEPTION 'invalid assignment' USING ERRCODE='P1001'; END IF;
    END IF;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION hosted.check_assignment() FROM PUBLIC;
CREATE TRIGGER ticket_assignment BEFORE UPDATE OF assignee_id ON hosted.tickets
    FOR EACH ROW EXECUTE FUNCTION hosted.check_assignment();

DROP TRIGGER ticket_version ON hosted.tickets;
CREATE TRIGGER ticket_version BEFORE UPDATE OF body,status,priority,assignee_id ON hosted.tickets
    FOR EACH ROW EXECUTE FUNCTION hosted.rotate_ticket_version();

CREATE TABLE hosted.ticket_activity (
    workspace_id text NOT NULL,
    ticket_id text NOT NULL,
    position bigint NOT NULL CHECK (position > 0),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    created boolean NOT NULL,
    changes jsonb NOT NULL,
    PRIMARY KEY (workspace_id,ticket_id,position),
    FOREIGN KEY (workspace_id,ticket_id) REFERENCES hosted.tickets(workspace_id,id)
);
ALTER TABLE hosted.ticket_activity ENABLE ROW LEVEL SECURITY;
CREATE POLICY read_activity ON hosted.ticket_activity FOR SELECT TO workngn_runtime
    USING (EXISTS (SELECT FROM hosted.resolve_membership(workspace_id)
                   WHERE role IN ('owner','member','viewer')));
GRANT SELECT ON hosted.ticket_activity TO workngn_runtime;

-- Writes already serialize on the ticket row. Allocate positions within
-- that ticket and never infer a creation event for pre-migration tickets.
CREATE FUNCTION hosted.record_ticket_activity() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE delta jsonb;
BEGIN
    SELECT jsonb_agg(jsonb_build_object('field',field,'from',before_value,'to',after_value) ORDER BY field)
    INTO delta FROM (VALUES
        ('assigneeID',coalesce(OLD.assignee_id::text,''),coalesce(NEW.assignee_id::text,'')),
        ('priority',coalesce(OLD.priority,''),NEW.priority),
        ('status',coalesce(OLD.status,''),NEW.status)
    ) AS fields(field,before_value,after_value)
    WHERE TG_OP='INSERT' OR before_value<>after_value;
    IF delta IS NOT NULL THEN
        INSERT INTO hosted.ticket_activity(workspace_id,ticket_id,position,created,changes)
        SELECT NEW.workspace_id,NEW.id,coalesce(max(position),0)+1,TG_OP='INSERT',delta
        FROM hosted.ticket_activity WHERE workspace_id=NEW.workspace_id AND ticket_id=NEW.id;
    END IF;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION hosted.record_ticket_activity() FROM PUBLIC;
CREATE TRIGGER record_activity AFTER INSERT OR UPDATE OF status,priority,assignee_id ON hosted.tickets
    FOR EACH ROW EXECUTE FUNCTION hosted.record_ticket_activity();

INSERT INTO hosted.schema_version VALUES (10);
