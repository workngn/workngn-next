-- Staging operators can configure an illustrative label and cap together.
-- Unconfigured workspaces keep their existing admission behavior.
ALTER TABLE hosted.workspaces
    ADD COLUMN plan_name text,
    ADD COLUMN seat_limit integer,
    ADD CHECK ((plan_name IS NULL) = (seat_limit IS NULL)),
    ADD CHECK (char_length(plan_name) BETWEEN 1 AND 60
               AND plan_name = btrim(plan_name) AND plan_name !~ '[[:cntrl:]]'),
    ADD CHECK (seat_limit > 0);

-- accept_invite already locks this workspace through commit. Plan changes
-- update the same row. Skipping the transition causes accept_invite to return
-- NULL before it creates or reactivates a membership. The invitation stays
-- pending and no plan details are exposed to an invitee.
CREATE FUNCTION hosted.check_seat() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
DECLARE cap integer;
BEGIN
    SELECT seat_limit INTO cap FROM hosted.workspaces WHERE id=NEW.workspace_id FOR UPDATE;
    IF cap IS NOT NULL AND cap <= (
        SELECT count(*) FROM hosted.memberships WHERE workspace_id=NEW.workspace_id AND active
    ) THEN RETURN NULL; END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER check_seat BEFORE UPDATE OF status ON hosted.invitations
    FOR EACH ROW WHEN (OLD.status='pending' AND NEW.status='accepted')
    EXECUTE FUNCTION hosted.check_seat();
REVOKE ALL ON FUNCTION hosted.check_seat() FROM PUBLIC;

CREATE FUNCTION hosted.workspace_usage(space text)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM 1 FROM hosted.resolve_membership(space) WHERE role='owner';
    IF NOT FOUND THEN RETURN NULL; END IF;
    RETURN (
        SELECT json_build_object(
            'plan', coalesce(w.plan_name,''),
            'seatLimit', w.seat_limit,
            'activeSeats', (SELECT count(*) FROM hosted.memberships WHERE workspace_id=space AND active),
            'channels', (SELECT count(*) FROM hosted.channels WHERE workspace_id=space),
            'messages', counts.posts,
            'replies', counts.replies,
            'tickets', (SELECT count(*) FROM hosted.tickets WHERE workspace_id=space)
        )::text
        FROM hosted.workspaces w CROSS JOIN (
            SELECT count(*) FILTER (WHERE parent_id IS NULL) AS posts,
                   count(parent_id) AS replies
            FROM hosted.messages WHERE workspace_id=space
        ) counts
        WHERE w.id=space
    );
END $$;
REVOKE ALL ON FUNCTION hosted.workspace_usage(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.workspace_usage(text) TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (9);
