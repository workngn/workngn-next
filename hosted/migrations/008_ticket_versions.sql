-- Scope versions to a single saved state, including after identical edits.
-- Existing runtime grants exclude this column on both insert and update.
ALTER TABLE hosted.tickets ADD COLUMN version uuid NOT NULL DEFAULT gen_random_uuid();

CREATE FUNCTION hosted.rotate_ticket_version() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    NEW.version := gen_random_uuid();
    RETURN NEW;
END $$;
CREATE TRIGGER ticket_version BEFORE UPDATE OF body ON hosted.tickets
    FOR EACH ROW EXECUTE FUNCTION hosted.rotate_ticket_version();
REVOKE ALL ON FUNCTION hosted.rotate_ticket_version() FROM PUBLIC;

INSERT INTO hosted.schema_version VALUES (8);
