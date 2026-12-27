-- Optional, synthetic staging module. Apply as the restricted migration
-- owner in a single transaction only on an isolated schema 19 exercise.
DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname=current_user AND
        (rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication))
       OR current_user<>(SELECT pg_get_userbyid(nspowner) FROM pg_namespace WHERE nspname='hosted')
       OR (SELECT array_agg(version ORDER BY version) FROM hosted.schema_version)
           IS DISTINCT FROM ARRAY(SELECT generate_series(1,19))
    THEN RAISE EXCEPTION 'expected schema 19 and its restricted owner'; END IF;
    IF to_regnamespace('workngn_service') IS NOT NULL THEN
        IF to_regprocedure('workngn_service.simulation_ok(boolean,name,name)') IS NULL
           OR NOT EXISTS (SELECT FROM workngn_service.approval WHERE NOT enabled)
        THEN RAISE EXCEPTION 'pause approval and verify the current service guard'; END IF;
    END IF;
    IF EXISTS (SELECT FROM hosted.workspaces WHERE plan_name IN
        ('Test 3','Test 8','Test failed','Test cancelled','Test refunded'))
    THEN RAISE EXCEPTION 'simulation labels already in use'; END IF;
END $$;
CREATE SCHEMA sandbox;
REVOKE ALL ON SCHEMA sandbox FROM PUBLIC;

CREATE TABLE sandbox.events (
    workspace_id text NOT NULL REFERENCES hosted.workspaces(id),
    event_id text PRIMARY KEY CHECK (event_id ~ '^e[0-9]{1,16}$'),
    step bigint NOT NULL CHECK (step > 0),
    kind text NOT NULL CHECK (kind IN ('paid','failed','refunded','cancelled')),
    invoice text NOT NULL,
    plan text NOT NULL,
    opens_invoice boolean NOT NULL,
    UNIQUE (workspace_id, step),
    CHECK (CASE WHEN kind = 'cancelled' THEN invoice = '' AND plan = ''
                ELSE invoice ~ '^i[0-9]{1,16}$' AND plan IN ('Test 3','Test 8') END)
);
-- A single invoice belongs to a single workspace, even across concurrent deliveries.
CREATE UNIQUE INDEX open_once ON sandbox.events(invoice) WHERE opens_invoice;

CREATE VIEW sandbox.invoices AS
SELECT DISTINCT ON (workspace_id, invoice) workspace_id, invoice, kind, plan, step
FROM sandbox.events WHERE invoice <> ''
ORDER BY workspace_id, invoice, step DESC;

CREATE FUNCTION sandbox.deliver(space text, event_key text, seq bigint, action text,
                                bill text, tier text)
RETURNS text LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    prior sandbox.events;
    opening boolean := false;
BEGIN
    IF space IS NULL OR event_key IS NULL OR seq IS NULL OR action IS NULL
        OR bill IS NULL OR tier IS NULL OR event_key !~ '^e[0-9]{1,16}$'
        OR action NOT IN ('paid','failed','refunded','cancelled')
        OR (action='cancelled' AND (bill<>'' OR tier<>''))
        OR (action<>'cancelled' AND (bill !~ '^i[0-9]{1,16}$' OR tier NOT IN ('Test 3','Test 8')))
    THEN RETURN 'rejected'; END IF;

    -- Serialize with both invitation acceptance and the other deliveries for this workspace.
    PERFORM 1 FROM hosted.workspaces WHERE id=space FOR UPDATE;
    IF NOT FOUND THEN RETURN 'rejected'; END IF;
    IF EXISTS (SELECT FROM sandbox.events
               WHERE (workspace_id,event_id,step,kind,invoice,plan)=(space,event_key,seq,action,bill,tier))
    THEN RETURN 'duplicate'; END IF;

    SELECT * INTO prior FROM sandbox.events WHERE workspace_id=space ORDER BY step DESC LIMIT 1;
    -- Explicitly configured workspaces cannot be adopted by the simulator.
    IF NOT FOUND AND EXISTS (SELECT FROM hosted.workspaces WHERE id=space AND seat_limit IS NOT NULL)
        THEN RETURN 'rejected'; END IF;
    IF seq-1::numeric <> coalesce(prior.step,0) THEN RETURN 'rejected'; END IF;
    CASE action
        WHEN 'paid' THEN
            IF prior.kind='failed' THEN
                IF (prior.invoice,prior.plan)<>(bill,tier) THEN RETURN 'rejected'; END IF;
            ELSE
                opening := true;
            END IF;
        WHEN 'failed' THEN
            IF prior.kind IS DISTINCT FROM 'paid' THEN RETURN 'rejected'; END IF;
            opening := true;
        WHEN 'refunded' THEN
            IF prior.kind IS DISTINCT FROM 'paid' OR (prior.invoice,prior.plan)<>(bill,tier)
            THEN RETURN 'rejected'; END IF;
        WHEN 'cancelled' THEN
            IF prior.kind IS NULL OR prior.kind NOT IN ('paid','failed') THEN RETURN 'rejected'; END IF;
    END CASE;

    INSERT INTO sandbox.events (workspace_id,event_id,step,kind,invoice,plan,opens_invoice)
        VALUES (space,event_key,seq,action,bill,tier,opening) ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN RETURN 'rejected'; END IF;

    UPDATE hosted.workspaces SET
        plan_name = CASE WHEN action='paid' THEN tier ELSE 'Test ' || action END,
        seat_limit = CASE WHEN action<>'paid' THEN 1 WHEN tier='Test 3' THEN 3 ELSE 8 END
        WHERE id=space;
    RETURN 'applied';
END $$;
REVOKE ALL ON FUNCTION sandbox.deliver(text,text,bigint,text,text,text) FROM PUBLIC;

-- Recompute the current entitlement independently of the materialized cap.
CREATE VIEW sandbox.entitlements AS
SELECT DISTINCT ON (workspace_id) workspace_id, kind,
       CASE WHEN kind='paid' THEN plan ELSE 'Test ' || kind END AS plan_name,
       CASE WHEN kind<>'paid' THEN 1 WHEN plan='Test 3' THEN 3 ELSE 8 END AS seat_limit
FROM sandbox.events ORDER BY workspace_id,step DESC;

CREATE FUNCTION sandbox.check_limit() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF EXISTS (SELECT FROM sandbox.entitlements e WHERE e.workspace_id=NEW.id
           AND (e.plan_name,e.seat_limit) IS DISTINCT FROM (NEW.plan_name,NEW.seat_limit))
    THEN RAISE EXCEPTION 'simulation and seat limit disagree'; END IF;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION sandbox.check_limit() FROM PUBLIC;
CREATE TRIGGER simulation_limit BEFORE UPDATE OF plan_name,seat_limit ON hosted.workspaces
    FOR EACH ROW EXECUTE FUNCTION sandbox.check_limit();

-- Keep the original usage counters and authorization. Neither service
-- role gets direct ledger access or the ability to submit events.
ALTER FUNCTION hosted.workspace_usage(text) RENAME TO baseline_usage;
REVOKE ALL ON FUNCTION hosted.baseline_usage(text) FROM workngn_runtime;
CREATE FUNCTION hosted.workspace_usage(space text) RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE summary text; simulation jsonb;
BEGIN
    PERFORM FROM hosted.workspaces w WHERE w.id=space AND EXISTS (
        SELECT FROM hosted.resolve_session() s JOIN hosted.memberships m USING(user_id)
            WHERE m.workspace_id=space AND m.active AND m.role='owner') FOR SHARE;
    IF NOT FOUND THEN RETURN NULL; END IF;
    summary:=hosted.baseline_usage(space);
    IF summary IS NULL THEN RETURN NULL; END IF;
    SELECT jsonb_build_object('status',e.kind,'invoices',(
        SELECT jsonb_agg(jsonb_build_object('id',i.invoice,'status',i.kind,'plan',i.plan)
                          ORDER BY i.step DESC)
        FROM (SELECT invoice,kind,plan,step FROM sandbox.invoices WHERE workspace_id=space
              ORDER BY step DESC LIMIT 5) i))
    INTO simulation FROM sandbox.entitlements e WHERE e.workspace_id=space;
    IF simulation IS NULL THEN RETURN summary; END IF;
    RETURN (summary::jsonb||jsonb_build_object('simulation',simulation))::text;
END $$;
REVOKE ALL ON FUNCTION hosted.workspace_usage(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.workspace_usage(text) TO workngn_runtime;
