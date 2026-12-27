# Workngn Next roadmap

[Track progress on GitHub](https://github.com/workngn/workngn-next/milestones), [start a personal workspace](../README.md#start-a-personal-workspace) or [try the local example](../README.md#try-a-local-review). The milestones describe what we plan to prove. They are not release dates.

See the [product and release standard](product-standard.md) for the target experience and the four release channels.

## The all-in-one workspace for people and agents.

Our [product goal](https://github.com/workngn/workngn-next/issues/47) is to connect conversations, project work and supervised agents across desktop and web. The first test is a project anyone can start locally. A developer checkout is optional in this workflow.

Imagine planning a small event. Write a message about finding a venue, turn it into a ticket and assign it to yourself. On the project board, set a priority and move the ticket into progress. Ask an agent to compare the venue notes you select. Review what the agent will receive and any cost before it runs. Return the approved comparison to the original discussion.

We will verify three connected parts of this experience.

- **Conversations.** Channels, private messages, threads, mentions, attachments, search and an inbox. A ticket made from a message keeps a link back to its context.
- **Projects.** A backlog, board and list show the same work. Tickets carry an owner, status, priority, history and dependencies.
- **Agents.** Choose roles, instructions, tools and spending limits. Assigning work and approving a paid action stay separate. Follow progress, give feedback and recover interrupted tasks.

An individual should be able to restart offline and find their work intact. Shared workspaces must also demonstrate access control for two people and an agent, including after a permission change. We will test the same journey on an installed desktop build and in a browser before claiming support.

## What you can try today

### Personal workspace

[Start locally](../README.md#start-a-personal-workspace) in a browser or [build the Mac app](../desktop/macos/README.md#build-locally) without Git or sign-in. Search a project’s messages and replies, create a linked ticket and find it on the board. Set priority, status and an assignee. Restart offline to reopen your work. Assignment alone never starts a run.

- **Local checklist.** Turn selected thread messages into tasks and open questions without a model.
- **[Manual handoff](manual-handoff.md).** Review a prompt, use your own tool independently and paste an answer. Saved prompts and answers are visible to anyone with local workspace access.
- **[Optional Codex tasks](codex.md#run-a-personal-task).** Review the account, scope and possible cost before each request. The [Mac setup](codex.md#connect-in-the-mac-app) uses a dedicated profile and has been tested with a simulated CLI. Live sign-in still needs owner verification.

Review the result, request a revision or accept it. Posting to the original thread requires a separate choice.

### Two-person staging test

The [shared workspace walkthrough](../hosted/BROWSER.md#try-two-people-locally) uses a local HTTPS server, PostgreSQL and two synthetic identities. We tested invitation review, joining with a role, replies, tickets linked to messages, competing edits and removal followed by read-only access through a new invitation. To keep invented data between sessions, [reopen a team exercise](../hosted/LOCAL.md) and approve each person again. Backups are unencrypted. The Mac app can open a separate window for the local exercise.

The [private staging service](../hosted/service/README.md) requires an operator-managed database, HTTPS and an identity provider. We tested it with a synthetic issuer. A local runner can prepare a checklist with separate approvals from the owner and operator. Public signup, hosted subscriptions and general-purpose team coding agents remain future work.

### Local Git review

Open [a Git checkout](../README.md#try-a-local-review). In the checkout’s project workspace, assign two independent subtasks to different local demo profiles. [Review each brief request in Goals](offline-jobs.md#prepare-briefs-from-goals). One worker runs by default. With a limit of two, the workers can run side by side. Each creates a Markdown file on a separate branch for review. Neither calls a model.

On Mac, [optional Codex setup](codex.md) lets you approve one request for a brief or an edit to as many as four tracked files, up to 32 KiB combined. Review the complete committed text before sending it to OpenAI. Usage charges may apply. Acceptance stays local. Coordinated changes support draft preview only.

If Workngn saved a GitHub receipt for a ticket, [inspect its status](../desktop/macos/README.md#check-a-pull-request-without-closing-the-workspace) or approve a read-only refresh for the accepted commit. Publishing from the Mac window remains disabled in development builds.

## 1. [Build Workngn with Workngn](https://github.com/workngn/workngn-next/milestone/1)

A contributor should be able to make a useful change to this repository without leaving the ticket to piece together a branch, a review and a pull request.

- [Connect a local coding tool](https://github.com/workngn/workngn-next/issues/2). Show the account mode, what will be shared and potential charges. Require approval before a real run.
- Ask the agent for a revision. Interrupt the task, recover it and [verify that another ticket's work stays separate](https://github.com/workngn/workngn-next/issues/4).
- Accept a specific commit, [open a matching draft and follow its checks](https://github.com/workngn/workngn-next/issues/3). Keep publishing credentials out of the coding agent.

We will link the actual pull request and document which steps still required manual intervention. A simulated provider or a generated task brief cannot establish this milestone.

## 2. [Fresh setup and public website](https://github.com/workngn/workngn-next/milestone/2)

Start on a clean computer. Follow the [website guide](https://github.com/workngn/workngn-next/issues/9), [verify the download](https://github.com/workngn/workngn-next/issues/11), start offline and recover a personal ticket after restart. Then open a checkout and complete the first review. Repeat the update and recovery process on each supported platform. Check the published instructions against the version people can actually obtain.

## 3. [Parallel agents and team workflows](https://github.com/workngn/workngn-next/milestone/3)

Take a [team discussion](https://github.com/workngn/workngn-next/issues/13) through planning, assignment and review. Give two agents separate tasks and explicit limits. [Stop one and recover its work](https://github.com/workngn/workngn-next/issues/12) while the other continues. Verify that the coordinator respects the owner's permissions and spending limits. Exercise self-hosted backup and restore with more than one user.

## 4. [Hosted private beta](https://github.com/workngn/workngn-next/milestone/4)

Use separate test organizations with overlapping ticket numbers. Verify [workspace boundaries](https://github.com/workngn/workngn-next/issues/8) through the app, storage, job queue and audit trail. [Enroll and revoke a local runner](https://github.com/workngn/workngn-next/issues/14), export data and close an account. Exercise [subscriptions and usage limits](https://github.com/workngn/workngn-next/issues/15) in test mode before enabling charges.

## 5. [Production readiness](https://github.com/workngn/workngn-next/milestone/5)

[Rehearse a migration, outage and rollback](https://github.com/workngn/workngn-next/issues/16) and record recovery times. Publish the supported environments, known issues, support routes and release evidence. The [launch review](https://github.com/workngn/workngn-next/issues/17) covers security, privacy, accessibility, reliability, operational ownership and remaining risks across the application, website and hosted service.
