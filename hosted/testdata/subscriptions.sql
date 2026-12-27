-- Disposable databases only. Installed explicitly by subscriptions_test.go.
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
