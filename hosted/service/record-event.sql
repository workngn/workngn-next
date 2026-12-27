-- Run only from psql on the isolated staging socket. No provider data.
\set ON_ERROR_STOP on
BEGIN;
SELECT sandbox.deliver(:'workspace', :'event', :'step'::bigint, :'action', :'invoice', :'tier') AS result
\gset
SELECT :'result' IN ('applied','duplicate') AS accepted
\gset
\if :accepted
COMMIT;
\echo Simulation :result
\else
ROLLBACK;
DO $$ BEGIN RAISE EXCEPTION 'simulation rejected, verify the workspace and event sequence'; END $$;
\endif
