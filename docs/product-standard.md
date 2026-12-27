# Workngn Next product and release standard

**The all-in-one workspace for people and agents.**

This is the target for the project. The [roadmap](roadmap.md) and the release notes identify what people can use today. A feature counts as complete when its main task, interruption and recovery paths work on real data at representative scale.

## What people should be able to do

| Area | Core capabilities | Acceptance journey |
| --- | --- | --- |
| Projects | Configurable work types and fields, workflows, permissions, assignments, priorities, labels, estimates, deadlines, dependencies, subtasks, backlogs, sprints, boards, lists, timelines, saved searches, bulk actions, automation and reports | Plan a sprint, spot a blocked dependency across projects, reassign work in bulk and inspect the history, capacity and outcome. Verify permissions, concurrent edits, undo or recovery and keyboard navigation. |
| Communication | Public and private channels, direct and group conversations, threads, mentions, reactions, rich text, attachments, search, saved items, notifications, presence, live calls, screen sharing, integrations and retention | Find an older thread, turn a reply into a ticket, follow the agent’s work and post an approved result back. Reopen on another device and verify unread state, notification choices and access after removal. |
| Agents | Roles, reusable instructions and tools, local and remote runners, goal decomposition, scheduling, parallel tasks, isolation, quotas, usage, approval, monitoring, review, revisions and audit history | Assign independent tasks, inspect exact inputs and costs, stop one run, recover after restart, compare the resulting changes, approve the intended commit and follow its pull request through checks and merge. |
| Desktop | Local-first start, optional account and provider connections, keyboard and assistive technology support, migration and recovery | Start from a clean Mac, create a first project, send a message, make a ticket and review an offline result without a terminal or sign-in. Reopen and recover work after a cancelled setup or interrupted upgrade. |
| Shared and hosted work | Invitations, access control, isolation, usage, subscriptions, export, ownership transfer, closure and recovery | Onboard two independent teams, revoke access during work, restore a backup, reconcile permissions and verify billing changes without exposing another workspace’s information. |

Measure time to first success, completion without assistance, error recovery and accessibility. Test empty and busy states, small screens, keyboard-only operation, long text, slow connections and offline behavior. Record the exact build and distinguish simulations from live trials. Never infer a successful native or provider journey from browser fixtures alone.

## Open-source release channels

| Channel | Target cadence | Purpose |
| --- | --- | --- |
| Test | Each key feature | Reproduce and review a feature on its exact commit. |
| Canary | Daily | Exercise recent integrated changes and flag regressions early. |
| Beta | Every two days | Validate a candidate across connected workflows, upgrades and recovery. |
| Stable | Weekly or on demand | Publish a supported build after release review. |

A due date starts a release review. If a check fails, document the blocker, keep the previous verified version available and retry after the fix. A requested stable release follows the same checks.

For every candidate, record the revision, channel, version, checks, changes, known limitations, upgrade steps, rollback procedure and artifact digests. Verify the published files and their links. Keep source changes, preview builds and supported releases distinct in the changelog and on the website. List only available downloads. Keep local ad hoc Mac archives private until distribution requirements are satisfied.

Stable review also covers installation on a clean Mac, signing and notarization for Mac distribution, data migration and restore, real user journeys, privacy, permissions and incident recovery. Deployment of the hosted service is a separate decision.
