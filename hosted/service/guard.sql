-- Install once as the migration owner after migrations 001 through 019.
-- Keep this schema out of backups. Installation never grants activation.
BEGIN;
CREATE SCHEMA workngn_service;
REVOKE ALL ON SCHEMA workngn_service FROM PUBLIC;

CREATE TABLE workngn_service.approval (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    cluster_id bigint NOT NULL,
    database_id oid NOT NULL,
    host text NOT NULL,
    issuer text NOT NULL,
    client_id text NOT NULL,
    runtime_login name NOT NULL,
    identity_login name NOT NULL,
    enabled boolean NOT NULL DEFAULT false,
    simulate boolean NOT NULL DEFAULT false,
    CHECK (runtime_login <> identity_login)
);

-- Keep ordinary stages independent of the optional simulator. References
-- to its objects are only resolved on the explicit opt-in branch.
CREATE FUNCTION workngn_service.simulation_ok(simulate boolean, runtime_name name, identity_name name)
RETURNS boolean LANGUAGE plpgsql STABLE SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF NOT simulate THEN
        RETURN to_regnamespace('sandbox') IS NULL AND to_regprocedure('hosted.baseline_usage(text)') IS NULL;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_namespace WHERE nspname='sandbox'
               AND nspowner=current_user::regrole)
        OR to_regprocedure('hosted.baseline_usage(text)') IS NULL
        OR to_regclass('sandbox.invoices') IS NULL
        OR to_regclass('sandbox.events') IS NULL
        OR to_regclass('sandbox.entitlements') IS NULL
        OR NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hosted.workspaces'::regclass
               AND tgname='simulation_limit' AND tgenabled='O')
    THEN RETURN false; END IF;
    RETURN NOT EXISTS (
        SELECT FROM pg_roles r WHERE rolname IN (runtime_name,identity_name) AND (
            has_schema_privilege(r.oid,'sandbox','USAGE,CREATE')
            OR has_function_privilege(r.oid,'sandbox.deliver(text,text,bigint,text,text,text)','EXECUTE')
            OR has_function_privilege(r.oid,'hosted.baseline_usage(text)','EXECUTE')
            OR EXISTS (SELECT FROM pg_class c WHERE c.relnamespace='sandbox'::regnamespace
                AND c.relkind IN ('r','v','p') AND (
                    has_any_column_privilege(r.oid,c.oid,'SELECT,INSERT,UPDATE,REFERENCES')
                    OR has_table_privilege(r.oid,c.oid,'DELETE,TRUNCATE,TRIGGER')))))
        AND NOT EXISTS (
            SELECT FROM hosted.workspaces w LEFT JOIN sandbox.entitlements e ON e.workspace_id=w.id
            WHERE (e.workspace_id IS NOT NULL AND
                (e.plan_name,e.seat_limit) IS DISTINCT FROM (w.plan_name,w.seat_limit))
                OR (e.workspace_id IS NULL AND w.plan_name IN
                   ('Test 3','Test 8','Test failed','Test cancelled','Test refunded')))
        AND NOT EXISTS (SELECT FROM sandbox.events GROUP BY workspace_id HAVING max(step)<>count(*));
END $$;
REVOKE ALL ON FUNCTION workngn_service.simulation_ok(boolean,name,name) FROM PUBLIC;

-- Neither service login may read the approval table, grants or session
-- history directly. Only report whether this exact binding is usable.
CREATE FUNCTION workngn_service.ready_v19(expected_host text, expected_issuer text,
    expected_client text, runtime_name name, identity_name name)
RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp AS $$
    SELECT NOT pg_is_in_recovery()
        AND current_setting('transaction_read_only')='off'
        AND current_setting('fsync')='on' AND current_setting('full_page_writes')='on'
        AND current_setting('synchronous_commit')='on'
        AND NOT EXISTS (SELECT FROM pg_roles WHERE rolname=current_user
            AND (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))
        AND session_user IN (runtime_name,identity_name)
        AND EXISTS (SELECT FROM workngn_service.approval a
            WHERE a.enabled AND workngn_service.simulation_ok(a.simulate,runtime_name,identity_name)
                AND a.cluster_id=(SELECT system_identifier FROM pg_control_system())
                AND a.database_id=(SELECT oid FROM pg_database WHERE datname=current_database())
                AND a.host=expected_host AND a.issuer=expected_issuer AND a.client_id=expected_client
                AND a.runtime_login=runtime_name AND a.identity_login=identity_name)
        AND (SELECT array_agg(version ORDER BY version) FROM hosted.schema_version)
            = ARRAY(SELECT generate_series(1,19))
        AND NOT EXISTS (SELECT FROM hosted.users u WHERE u.closed_at IS NOT NULL AND (
            EXISTS (SELECT FROM hosted.memberships m WHERE m.user_id=u.id AND m.active)
            OR EXISTS (SELECT FROM hosted.sessions s WHERE s.user_id=u.id AND s.active)))
        AND (SELECT count(*) FROM pg_trigger WHERE tgenabled='O' AND
            (tgrelid,tgname) IN (('hosted.memberships'::regclass,'ownership_membership'),
                                 ('hosted.assignment_refs'::regclass,'ownership_name')))=2
        AND (SELECT count(*) FROM pg_trigger WHERE tgenabled='O' AND
            (tgrelid,tgname) IN (('hosted.sessions'::regclass,'require_open_session'),
                                 ('hosted.memberships'::regclass,'require_open_member')))=2
        AND NOT EXISTS (SELECT FROM hosted.workspaces w WHERE NOT EXISTS (
            SELECT FROM hosted.memberships m WHERE m.workspace_id=w.id AND m.active AND m.role='owner'))
        AND NOT EXISTS (SELECT FROM hosted.identities WHERE issuer<>expected_issuer)
        AND (SELECT count(*) FROM pg_roles WHERE
            rolname IN (runtime_name,identity_name,'workngn_runtime','workngn_identity')
            AND NOT (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls)
            AND rolcanlogin=(rolname IN (runtime_name,identity_name)))=4
        AND pg_has_role(runtime_name,'workngn_runtime','USAGE')
        AND pg_has_role(identity_name,'workngn_identity','USAGE')
        AND NOT EXISTS (
            SELECT FROM pg_roles r,pg_roles m WHERE r.rolname IN (runtime_name,identity_name)
                AND m.oid<>r.oid AND pg_has_role(r.oid,m.oid,'MEMBER')
                AND (r.rolname,m.rolname) NOT IN
                    ((runtime_name,'workngn_runtime'),(identity_name,'workngn_identity')))
        AND NOT EXISTS (
            SELECT FROM pg_roles r WHERE r.rolname IN (runtime_name,identity_name) AND (
                has_database_privilege(r.oid,current_database(),'CREATE')
                OR has_schema_privilege(r.oid,'public','CREATE')
                OR has_schema_privilege(r.oid,'hosted','CREATE')
                OR has_schema_privilege(r.oid,'workngn_service','CREATE')
                OR NOT has_schema_privilege(r.oid,'hosted','USAGE')
                OR has_function_privilege(r.oid,'hosted.issue(text,text,text)','EXECUTE')<>(r.rolname=identity_name)
                OR has_function_privilege(r.oid,'hosted.resolve_session()','EXECUTE')<>(r.rolname=runtime_name)
                OR has_function_privilege(r.oid,'hosted.workspace_usage(text)','EXECUTE')<>(r.rolname=runtime_name)
                OR has_function_privilege(r.oid,'hosted.ownership(text,text,uuid,uuid)','EXECUTE')<>(r.rolname=runtime_name)
                OR has_function_privilege(r.oid,'hosted.post_mentioned_message(text,text,text,text,uuid[])','EXECUTE')<>(r.rolname=runtime_name)
                OR has_function_privilege(r.oid,'hosted.set_reaction(text,text,text,text,boolean)','EXECUTE')<>(r.rolname=runtime_name)
                OR has_function_privilege(r.oid,'hosted.prepare_closure()','EXECUTE')<>(r.rolname=runtime_name)
                OR has_function_privilege(r.oid,'hosted.close_account(uuid)','EXECUTE')<>(r.rolname=runtime_name)
                OR has_function_privilege(r.oid,'hosted.lock_owner(text)','EXECUTE')))
        AND (SELECT count(*) FROM pg_class WHERE relnamespace='hosted'::regnamespace AND relkind='r')=18
        AND NOT EXISTS (
            SELECT FROM pg_roles r,pg_class c
            WHERE r.rolname IN (runtime_name,identity_name)
              AND c.relnamespace IN ('hosted'::regnamespace,'workngn_service'::regnamespace)
              AND c.relkind IN ('r','v','p') AND (
                has_table_privilege(r.oid,c.oid,'DELETE,TRUNCATE,TRIGGER')
                OR has_any_column_privilege(r.oid,c.oid,'SELECT')<>
                    (r.rolname=runtime_name AND c.relname IN ('tickets','messages','message_reactions','channels','ticket_activity','ticket_checklists'))
                OR (has_any_column_privilege(r.oid,c.oid,'SELECT') AND NOT c.relrowsecurity)
                OR (has_any_column_privilege(r.oid,c.oid,'INSERT,UPDATE')
                    AND (r.rolname<>runtime_name OR c.oid<>'hosted.tickets'::regclass))))
        AND NOT EXISTS (
            SELECT FROM pg_attribute a WHERE a.attrelid='hosted.tickets'::regclass
                AND a.attnum>0 AND NOT a.attisdropped AND (
                has_column_privilege(runtime_name,a.attrelid,a.attnum,'UPDATE')<>
                    (a.attname IN ('body','priority','status','assignee_id'))
                OR has_column_privilege(runtime_name,a.attrelid,a.attnum,'INSERT')<>
                    (a.attname IN ('workspace_id','id','body','channel_id','message_id'))))
$$;
REVOKE ALL ON FUNCTION workngn_service.ready_v19(text,text,text,name,name) FROM PUBLIC;
GRANT USAGE ON SCHEMA workngn_service TO workngn_runtime,workngn_identity;
GRANT EXECUTE ON FUNCTION workngn_service.ready_v19(text,text,text,name,name) TO workngn_runtime,workngn_identity;
COMMIT;
