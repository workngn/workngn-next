-- Older tickets had no timestamp or source. Give them deterministic positions
-- by ID. Leave both source fields empty for tickets created independently.
ALTER TABLE hosted.tickets
    ADD COLUMN channel_id text,
    ADD COLUMN message_id text,
    ADD COLUMN position bigint,
    ADD CHECK ((channel_id IS NULL) = (message_id IS NULL)),
    ADD FOREIGN KEY (workspace_id,channel_id,message_id)
        REFERENCES hosted.messages(workspace_id,channel_id,id),
    ADD UNIQUE (workspace_id,channel_id,message_id);

WITH numbered AS (
    SELECT workspace_id,id,row_number() OVER (PARTITION BY workspace_id ORDER BY id) AS n
    FROM hosted.tickets
)
UPDATE hosted.tickets t SET position = numbered.n
FROM numbered WHERE t.workspace_id = numbered.workspace_id AND t.id = numbered.id;

ALTER TABLE hosted.tickets
    ALTER COLUMN position SET NOT NULL,
    ADD CHECK (position > 0),
    ADD UNIQUE (workspace_id,position);

-- Serialize all ticket inserts within one workspace through commit. Otherwise
-- a page cursor could skip a slower insert that got an earlier position.
CREATE FUNCTION hosted.ticket_position() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended('tickets/' || NEW.workspace_id, 0));
    SELECT coalesce(max(position),0)+1 INTO NEW.position
        FROM hosted.tickets WHERE workspace_id=NEW.workspace_id;
    RETURN NEW;
END $$;
CREATE TRIGGER ticket_position BEFORE INSERT ON hosted.tickets
    FOR EACH ROW EXECUTE FUNCTION hosted.ticket_position();
REVOKE ALL ON FUNCTION hosted.ticket_position() FROM PUBLIC;

-- Existing ticket policies still require active membership for all rows.
-- Runtime edits can change only body, never source, ID or position.
REVOKE INSERT ON hosted.tickets FROM workngn_runtime;
GRANT INSERT (workspace_id,id,body,channel_id,message_id) ON hosted.tickets TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (6);
