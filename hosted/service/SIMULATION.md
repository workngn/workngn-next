# Exercise seat limits and invoice status

Use a disposable, isolated **team HTTPS staging database** with schema 18,
the current [service guard](README.md#check-and-install-the-service-guard)
and invented identities only. The simulator runs entirely in PostgreSQL.
There are no prices, payment requests, provider connections or webhooks.
The Mac local exercise and the normal migration sequence omit it.

## Enable once

Run from `hosted` as the restricted migration owner. Check that `socket`
names the exercise's private local PostgreSQL socket and `staging` is the
intended disposable database. Use the approved service installation from
the [runbook](README.md). For an older guard without `approval.simulate`,
use a new disposable database. Never install on a shared or live service.

1. Record the target workspace ID from **People** and verify it separately.
   Use a workspace with no configured plan. Existing manually configured
   plans cannot be taken over. The labels `Test 3`, `Test 8`, `Test failed`,
   `Test cancelled` and `Test refunded` are reserved for this simulation.
2. Pause approval using the [service procedure](README.md), stop the
   process and take a private backup. Review [subscriptions.sql](subscriptions.sql).
   The SQL installs a separate ledger and wraps the owner usage query.
   Neither service login can read the ledger or deliver events.
3. Install atomically on the stopped exercise. Stop on any error.

```sh
psql -X -w -h "$socket" -U migrator -d staging -v ON_ERROR_STOP=1 \
  --single-transaction -f service/subscriptions.sql \
  -c "UPDATE workngn_service.approval SET simulate=true WHERE NOT enabled RETURNING simulate"
```

Require one returned row showing true. Recheck the approved database,
identity and service roles. Only then re-enable that installation and
restart. A missing module, unexpected installation, mismatched caps,
incomplete event sequence or direct ledger grant fails readiness. Keep
approval disabled until discrepancies are reconciled.

## Apply one synthetic event

Set `workspace` to the exact ID from step 1. Use only invented event and
invoice references. Execute the local script once for each intended change.
This applies the event immediately, including its seat limit.

```sh
psql -X -w -h "$socket" -U migrator -d staging \
  -v workspace="$workspace" -v event=e101 -v step=1 -v action=paid \
  -v invoice=i101 -v tier='Test 3' -f service/record-event.sql
```

Expect `Simulation applied`. An exact retry reports `Simulation duplicate`
without changing anything. A rejected transition exits with an error.
Before retrying a failed command check the exact workspace and the current
step privately. Reusing an event ID with different data is rejected.
The script accepts only the [illustrative transitions](../README.md#synthetic-subscription-lifecycle).
For this example a failed renewal uses event `e102`, step `2`, action
`failed`, invoice `i102` and tier `Test 3`. To cancel after that failure,
use event `e103`, step `3`, action `cancelled` and pass
`-v invoice='' -v tier=''`. No application account can send these events.

An owner can check **People → View usage → Refresh usage**. A cancellation
changes admission to a one-seat limit while leaving the last invoice
status intact. Existing people keep their access, even above the limit.
Pending invitations can be retried while unexpired when space becomes
available. Confirm a member cannot see the summary.

## Stop and recover

Pause the service before recovery. Preserve the `hosted` **and** `sandbox`
schemas together in one consistent logical dump. Exclude all access data
specified in the [service recovery guide](README.md) and the service
approval schema. Never restore just a cap or just the event stream.
Compare the event sequence, latest invoice states and seat limits with
independent operator records, then replay missing synthetic events in order.
Exact retries are safe. Keep access disabled if anything cannot be verified.

Restore into a fresh isolated cluster, reconcile memberships and closures,
install a fresh guard, and set `simulate=true` explicitly on the verified
approval row before enabling it. Exercise the owner and non-owner checks
again. Keep the ledger private. It retains event and invoice references
without automatic expiry. There is no in-place uninstall. To discard the
exercise, retire its isolated environment. A new default installation has
no simulator or seat cap.
