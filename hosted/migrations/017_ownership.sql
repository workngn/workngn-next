-- Offers are temporary authority, never portable content.
CREATE TABLE hosted.ownership_offers (
    workspace_id text PRIMARY KEY,
    sender text NOT NULL,
    recipient text NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp()+interval '24 hours',
    CHECK (sender<>recipient),
    FOREIGN KEY (workspace_id,sender) REFERENCES hosted.memberships(workspace_id,user_id),
    FOREIGN KEY (workspace_id,recipient) REFERENCES hosted.memberships(workspace_id,user_id)
);

ALTER TABLE hosted.sessions ADD COLUMN transfer_review jsonb,
    ADD COLUMN transfer_before timestamptz, ADD COLUMN transfer_ref uuid;

-- Removal, suspension, closure and rejoining must never revive an offer.
CREATE FUNCTION hosted.invalidate_offer() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    DELETE FROM hosted.ownership_offers WHERE workspace_id=NEW.workspace_id
        AND (sender=NEW.user_id OR recipient=NEW.user_id);
    RETURN NEW;
END $$;
CREATE TRIGGER ownership_membership AFTER UPDATE ON hosted.memberships
    FOR EACH ROW WHEN ((OLD.role,OLD.active,OLD.direct_period) IS DISTINCT FROM
                       (NEW.role,NEW.active,NEW.direct_period)) EXECUTE FUNCTION hosted.invalidate_offer();
CREATE TRIGGER ownership_name AFTER UPDATE ON hosted.assignment_refs
    FOR EACH ROW WHEN (OLD.display_name IS DISTINCT FROM NEW.display_name)
    EXECUTE FUNCTION hosted.invalidate_offer();

CREATE FUNCTION hosted.ownership(space text, operation text, candidate uuid, confirmation uuid)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    auth hosted.sessions%ROWTYPE;
    offer hosted.ownership_offers%ROWTYPE;
    actor_role text; current_owner text; next_owner text;
    workspace_name text; revision bigint; state text;
    snapshot jsonb; details jsonb; deadline timestamptz; reference uuid;
BEGIN
    SELECT * INTO auth FROM hosted.sessions WHERE id=current_setting('workngn.session',true)
        AND active AND expires_at>clock_timestamp() FOR UPDATE;
    IF NOT FOUND THEN RETURN NULL; END IF;
    IF operation<>'review' THEN
        IF confirmation IS NULL OR confirmation IS DISTINCT FROM auth.transfer_ref
            OR auth.transfer_review->>'workspaceID' IS DISTINCT FROM space THEN RETURN NULL; END IF;
        IF operation='offer' THEN candidate:=(auth.transfer_review->>'memberID')::uuid;
        ELSE candidate:=NULL; END IF;
    END IF;
    UPDATE hosted.sessions SET transfer_ref=NULL,transfer_review=NULL,transfer_before=NULL WHERE id=auth.id;

    -- Follow the same workspace serialization order as role changes.
    SELECT name,membership_revision INTO workspace_name,revision FROM hosted.workspaces
        WHERE id=space AND EXISTS (SELECT FROM hosted.memberships
            WHERE workspace_id=space AND user_id=auth.user_id AND active) FOR NO KEY UPDATE;
    IF NOT FOUND THEN RETURN NULL; END IF;
    SELECT role INTO actor_role FROM hosted.memberships
        WHERE workspace_id=space AND user_id=auth.user_id AND active;
    IF NOT FOUND THEN RETURN NULL; END IF;

    SELECT * INTO offer FROM hosted.ownership_offers WHERE workspace_id=space AND expires_at>clock_timestamp();
    IF candidate IS NOT NULL THEN
        IF actor_role<>'owner' OR offer.id IS NOT NULL THEN RETURN NULL; END IF;
        SELECT user_id INTO next_owner FROM hosted.assignment_refs WHERE workspace_id=space AND member_id=candidate;
        current_owner:=auth.user_id;
        state:='proposed';
    ELSIF auth.user_id IN (offer.sender,offer.recipient) THEN
        current_owner:=offer.sender;
        next_owner:=offer.recipient;
        state:=CASE WHEN auth.user_id=offer.sender THEN 'outgoing' ELSE 'incoming' END;
    ELSIF operation='review' THEN
        RETURN json_build_object('state',CASE WHEN actor_role<>'owner' THEN 'none'
            WHEN offer.id IS NULL THEN 'choose' ELSE 'busy' END)::text;
    ELSE RETURN NULL;
    END IF;

    -- Freeze display names across comparison and commit. Never expose
    -- issuer IDs, user IDs, membership periods or the private offer ID.
    PERFORM FROM hosted.memberships WHERE workspace_id=space AND user_id IN (current_owner,next_owner)
        ORDER BY user_id FOR UPDATE;
    PERFORM FROM hosted.assignment_refs WHERE workspace_id=space AND user_id IN (current_owner,next_owner)
        ORDER BY user_id FOR SHARE;
    IF offer.id IS NOT NULL AND NOT EXISTS (SELECT FROM hosted.ownership_offers
        WHERE workspace_id=space AND id=offer.id AND expires_at>clock_timestamp()) THEN RETURN NULL; END IF;
    SELECT jsonb_build_object('state',state,'name',workspace_name,'workspaceID',space,
        'ownerID',a.member_id,'ownerName',a.display_name,'memberID',b.member_id,'memberName',b.display_name)
        INTO details
        FROM hosted.assignment_refs a JOIN hosted.assignment_refs b USING (workspace_id)
        JOIN hosted.memberships x ON x.workspace_id=a.workspace_id AND x.user_id=a.user_id
        JOIN hosted.memberships y ON y.workspace_id=b.workspace_id AND y.user_id=b.user_id
        WHERE a.workspace_id=space AND a.user_id=current_owner AND b.user_id=next_owner
            AND x.active AND x.role='owner' AND y.active AND y.role='member';
    IF NOT FOUND OR auth.expires_at<=clock_timestamp() THEN RETURN NULL; END IF;
    snapshot:=details||jsonb_build_object('revision',revision,'offer',offer.id);
    IF operation='review' THEN
        deadline:=least(auth.expires_at,offer.expires_at,clock_timestamp()+interval '2 minutes');
        reference:=gen_random_uuid();
        UPDATE hosted.sessions SET transfer_ref=reference,transfer_review=snapshot,transfer_before=deadline
            WHERE id=auth.id;
        RETURN (details||jsonb_build_object('confirmation',reference,'confirmBefore',deadline,
                                           'expiresAt',offer.expires_at))::text;
    END IF;
    IF auth.transfer_before IS NULL OR auth.transfer_before<=clock_timestamp()
        OR snapshot IS DISTINCT FROM auth.transfer_review THEN RETURN NULL; END IF;

    IF operation='offer' AND state='proposed' THEN
        DELETE FROM hosted.ownership_offers WHERE workspace_id=space;
        INSERT INTO hosted.ownership_offers(workspace_id,sender,recipient) VALUES (space,current_owner,next_owner);
    ELSIF (operation='cancel' AND state='outgoing') OR (operation='decline' AND state='incoming') THEN
        DELETE FROM hosted.ownership_offers WHERE workspace_id=space;
    ELSIF operation='accept' AND state='incoming' THEN
        UPDATE hosted.memberships SET role='owner' WHERE workspace_id=space AND user_id=next_owner;
        UPDATE hosted.memberships SET role='member' WHERE workspace_id=space AND user_id=current_owner;
        UPDATE hosted.invitations SET status='revoked' WHERE workspace_id=space
            AND invited_by=current_owner AND status='pending';
    ELSE RETURN NULL;
    END IF;
    UPDATE hosted.workspaces SET membership_revision=membership_revision+1 WHERE id=space;
    RETURN '{}';
END $$;

REVOKE ALL ON FUNCTION hosted.invalidate_offer(),hosted.ownership(text,text,uuid,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION hosted.ownership(text,text,uuid,uuid) TO workngn_runtime;
INSERT INTO hosted.schema_version VALUES (17);
