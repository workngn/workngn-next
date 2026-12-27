# Shared workspace walkthrough

The hosted package provides a staging client for the HTTPS API. The personal app runs independently. No listener or identity provider is enabled by importing this package.

For a staged OpenID Connect flow with a server-side callback, see
[OpenID Connect sign-in](OIDC.md). That handler mounts the browser and
API together. The separate wiring below is for an existing proof verifier.

## Mount the client

Use a dedicated HTTPS origin for both handlers, with the same trusted host including any nonstandard port. Configure the API with separate identity and runtime database pools as described in [the storage guide](README.md). The following wiring assumes a configured API and a trusted sign-in module.

```go
mux := http.NewServeMux()
mux.Handle("/api/", api)
mux.Handle("/team/", hosteddb.TeamBrowser(api.Gate.Host, signInModule))
```

An empty module disables sign-in. The operator supplies a reviewed JavaScript module exporting a default async function. On a sign-in click it obtains a fresh, single-use proof via the operator’s same-origin integration. The API verifier must validate identity, issuer, audience, expiry and replay protections independently. This code runs with access to the whole client. Never build it from request data, embed secrets in it or use the test verifier in a deployment.

## Return to a session

Reloading brings you back to the workspace chooser while your [browser session](HTTP.md#browser-session) is valid. No identity prompt is needed and the one-hour limit stays the same. Unsaved text is discarded. Sign in again after expiry or if an older session lacks the recovery cookie. Allow cookies for this site.

Use **Check session** after an outage or when another tab changes the account. This reads the current session without replaying a save. Signing out or replacing the account in another tab clears the old view and drafts. Sign out before leaving a shared device. If sign-out could not be confirmed, check the session and try signing out again.

The client keeps drafts, workspace data and the CSRF value in memory. Each protected operation checks permission on the server. The active view refreshes about every four seconds and when returning to a tab. It clears the workspace if access cannot be verified. Removal cannot retract content already seen or copied.

## Request an invitation

1. The owner opens **People → Manage access** and shares the workspace ID privately with the prospective teammate.
2. The teammate signs in, opens **Workspaces → Request an invitation**, enters that workspace ID and chooses **Create request**. Send only the request code to the owner. Keep this page open to compare the reference or revoke the request.
3. In **People**, the owner enters the code and selects **Review request**. Compare the entire confirmation reference directly with the requester through a separate trusted channel. A reference ties the request to a signed-in account. It cannot verify someone's name. If anything differs, cancel.
4. The owner confirms the comparison, chooses **Viewer** or **Member** and selects **Confirm invitation**. Send both invitation IDs privately. Workngn sends nothing automatically.
5. The teammate returns to **Workspaces**, enters both IDs under **Have an invitation?** and checks the workspace and role. Only **Accept invitation** joins the workspace.

Requests expire after at most 15 minutes and end on sign-out. A new request replaces the previous one across all workspaces for that account. Once the owner creates an invitation, the request is spent. The invitation is separate and the owner can revoke it. If you already know the exact verified provider and recipient IDs, **Invite by identity provider** remains available.

### When someone cannot join

**Owners** can check for room while reviewing a request and after creating an invitation. **Check seats again** updates the result without changing the invitation. A full workspace can still issue invitations. Open **People → View usage** to check the limit. Let the recipient know when a seat opens.

**Invitees** can lose the last seat between review and acceptance. If joining fails and the server confirms the invitation is still pending, ask the owner to check for room. Use **Review invitation again** to recheck the workspace and role, then choose **Accept invitation**. If you left the page, enter the same two IDs under **Have an invitation?**. Ask for a new invitation if the old one expired or was revoked. If the result is uncertain, check your workspaces first.

## Choose a display name

Open **People** in the shared workspace. Everyone, including a viewer, can choose their own name for this workspace. Enter up to 60 characters and choose **Save name**. Save an empty field to clear the name. If another tab saved a change first, compare the saved name with your draft before trying again.

These names are voluntary and unverified. Leave out email addresses and private details. Only the operator’s identity provider can verify an identity. A name does not change someone’s role. Owners manage invitations and access separately.

The directory and conversations update when names change. The open board and list refresh assignments automatically. Reload an individual ticket to refresh its history. Matching names include a short reference. People without names have a role and reference. Removed members leave the directory and their old messages show **Former member**.

## React to a post or reply

In a team channel, choose **Like** (👍), **Celebrate** (🎉) or **Looking** (👀) below a message. Tap again to undo, or use Tab and Space or Enter. Each person counts once per reaction. Counts and names refresh while the channel is open.

Owners and members can react. Viewers can see who reacted. Reactions remain in channel history after removal from the workspace, with the name shown as **Former member**. Direct messages have no reactions.

## Send a direct message

1. In a workspace choose **Direct messages** (**Messages** on a phone). Find the teammate under **Start a conversation** or **Conversations**. Names are unverified. Open **Verify member references** and compare the full reference with the other person’s **Your member reference** in the same workspace. References differ across workspaces.
2. Open the conversation and check the name above the messages. Use **Verify recipient** to compare both full references. Enter sends the text and Shift+Enter adds a line break. Both participants must be active owners or members to send.
3. Use the name above a conversation to switch chats or choose another teammate. Return through **Direct messages** to resume a conversation. New messages arrive while the tab is active. After reload, choose the workspace again. Drafts stay separate from channels and other recipients in this tab. Reloading, switching workspaces or losing access discards unsent text.

Only the two active participants can read the conversation in Workngn. Other workspace owners have no special access. If either participant becomes a viewer, both can read existing messages but neither can send. Removal closes the conversation for both. Rejoining starts fresh. A failed access check hides the conversation. Once access returns, reopen it to check which messages arrived before retrying.

The server and its backups store the messages. This is access control without end-to-end encryption. Others may retain copies of content they already saw. Direct messages stay out of channels, ticket creation, agent requests, member directories and contribution downloads.

## Download your contributions

Open **People** in a workspace and choose **Download my contributions**. Owners, members and viewers can save their own display name, posts and replies as `workngn-contributions.json`. The file excludes tickets and other people’s messages. Protect it like any other copy of your conversations.

The browser reads up to 25 messages at a time. New posts in channels it has already read can be missed. Start a fresh download if you need to include them. **Cancel download** discards the collected pages. The browser checks access once more before requesting the download. An interrupted transfer, loss of access or a file over 64 MiB stops preparation without offering a partial file. Losing access later cannot recall a file you already saved.

The [staging export protocol](HTTP.md#export-your-contributions) describes the fields and page cursors.

## Check workspace usage

As an owner, open **People → View usage**. The summary shows when you checked usage, how many seats are in use and how many channels, messages, replies and tickets the workspace holds. Only owners can see it. Owners, members and viewers use one seat each. Pending invitations reserve no seats.

With a [staging plan](README.md#workspace-usage-and-seats), you can see how many seats are available or why new joins are blocked. At or above the limit, nobody new can join. Existing members keep access. Without a configured plan, you see the active count alone.

In an [operator-enabled simulation](service/SIMULATION.md), **If the plan changes** compares Test 3, Test 8 and cancellation using the current team size. Everyone keeps their roles, access and work. Cancellation, a failed renewal or a refund sets the limit to one seat. Cancellation leaves earlier test invoices unchanged. Only the staging operator can change the simulated plan. No payment is collected.

After a change, choose **Refresh usage** to check again without clearing your invitation draft. Once a seat opens, invitees can retry a pending invitation if it has not expired or been revoked. **Hide usage** clears the snapshot, even during a refresh.

## Find a ticket, message or reply

Open **Search workspace** from a channel, direct conversation, ticket board, list or ticket reader. The keyboard shortcut is ⌘K on Mac or Ctrl+K. Check the workspace name, type a word or phrase and press Enter. Matching ignores case and treats punctuation literally. Search covers shared ticket IDs and text, public channel posts and replies. It excludes direct messages and unsent drafts.

Use Tab and Enter to open a ticket or focus the exact post or reply. Return to the original channel, thread, direct conversation or ticket list to resume a draft. Escape closes the dialog. Finish or cancel an open ticket edit before searching.

The browser checks authorized pages when you submit. It does not send the search text to the server, put it in the URL or save it. Each batch reads up to eight pages of 25 items, plus an access check, and shows at most 20 matches. **Partial results** means more records may remain even when a batch has no matches. **Continue search** replaces the current results. **Stop search** cancels the current scan. Run the search again for recent changes.

Closing the dialog, hiding the tab or losing workspace access clears the search. This staging approach may transfer many authorized records when a workspace grows. There is no separate search index.

## Mention a teammate

When writing a channel post or reply, type **@** at the start of a word or choose **Mention a member**. Search for a name, use the arrow keys and press Enter to select. Compare the reference beside matching names. Escape cancels the picker and leaves any typed @ in the draft. Select up to ten other current members, including viewers. Remove a selection with its × button. Only selected people get an inbox entry. Plain text alone cannot mention anyone.

Choose **Mentions** to see your newest mentions in this workspace. **Refresh mentions** checks for new ones. Open an entry to focus the original channel post or reply. Everyone with workspace access can see the selections on the shared post. Names follow the current directory. Removed members appear as **Former member**. Mentions remain part of channel history if a teammate rejoins. Direct messages stay separate. No external notifications are sent.

## Follow a ticket from a channel

Choose **Make ticket** on a channel post or reply to review the text before creating a ticket. Once linked, the post or reply shows **Open ticket** with the current status and a short excerpt. Viewers can follow links too. Press Enter to open the ticket, then choose **Open conversation** to focus the original post or reply.

Channel refreshes pick up new links and edits even without new messages. If someone creates a ticket while you are drafting one for the same post, choose **Open existing ticket** to see it. Your draft cannot overwrite it. Direct messages have no ticket links.

## Triage shared tickets

Open **Tickets** and choose **List** or **Board**. The board groups cards by status, with each column stacked on a phone. Filter by status, priority and assignee together. Both views share the same filters. **Clear filters** shows all tickets. The active tab checks for changes every four seconds. **Refresh** checks immediately.

Open a card with Enter. To move it, choose **Update details**, select a new status and save. **All tickets** returns to the selected view and focuses the card if it still matches the filters. For a linked ticket, **Open conversation** returns to its source message or reply.

Owners and members can start a standalone ticket with **New ticket**. **Hide form** keeps unsent text available under **Resume draft**. The draft and filters stay in memory in this workspace. Reloading the page, switching workspaces or losing access clears them.

Owners and members can open a ticket and choose **Update details**. Assign it to an active owner or member or leave it unassigned. Check the person in **People** before assigning work. Your own assignment is labeled **You**. Member references work only in their workspace. An inactive assignment can be kept or cleared. Viewers can inspect tickets and activity.

**Save details** checks the version you opened. If another person saved first, compare the latest saved text and details with your draft, then decide whether to **Save reviewed details**. The same check applies to edits of the ticket text. **Reload ticket** opens the latest saved version.

**Activity** lists changes to assignment, priority and status in save order. Each page shows up to ten entries. **Show more activity** loads the next page. Ticket descriptions and sign-in identities stay out of this list. Older tickets start recording activity after migration.

## Try two people locally

Use a disposable worker with the [PostgreSQL prerequisites](README.md), Node.js, a resolvable `@playwright/test` package, and its Chromium and WebKit browsers. If the browser cache is under your home directory, set `PLAYWRIGHT_BROWSERS_PATH` to its absolute location first because the database test isolates the home directory. From the repository root run

```sh
cd hosted
go test -race -tags teamsmoke -count=1 -run '^TestTeamBrowserWalkthrough$' .
```

The channel walkthrough configures a two-seat example plan only in its test database. The test creates a temporary PostgreSQL cluster and a loopback TLS server. Its synthetic identity adapter exists only in the test build. Two independent browser profiles use the real session and authorization paths. No public staging service or real accounts are involved.

1. A keyboard user signs in on desktop Chromium, creates a workspace and posts in a channel.
2. The owner creates a member invitation. Pass both IDs privately to the intended recipient. They review the name and role in a 390-pixel WebKit window before accepting.
3. The member replies while keeping a channel draft. Returning members choose an active workspace by name and role. Matching names include a workspace ID to distinguish them.
4. Both people choose **Make ticket** on the same reply and review the proposed text. The first save creates one ticket. The other person keeps their draft and can open the existing ticket. **Tickets** lists both linked and standalone tickets. **Open conversation** returns to the exact source in the thread.
5. Both edit the same standalone ticket. Each save requires the version originally read. If a teammate saved first, the editor displays the latest saved text beside the unsaved draft. Compare and adjust the draft before choosing **Save reviewed changes**. The same check applies again on every save.
6. Both people change the same ticket’s details and review a conflict. They combine filters, inspect activity and switch between list and board. One teammate moves a card and adds tickets while the other keeps an unsent draft. They check all four columns, keyboard focus, a narrow screen and a return to the exact source reply.
7. Save your contributions and inspect the JSON. Check that a viewer can export only their own contributions. Cancel a download during its second batch and retry after an interrupted request.
8. The owner confirms removal while another member window is preparing a download. No file is offered. The member loses the open board and editor, and the workspace disappears from the directory. A new invitation as a viewer restores read access only. They check that a second workspace can reuse the same ticket ID with independent details and history. Both people sign out.

Choose **Channels** on narrow screens to switch channels. The workspace name at the top opens the workspace chooser. Enter sends a message and Shift+Enter adds a line break. Workspace changes, sign-out and reload discard unsaved text.

A second walkthrough uses three independent browser sessions and two workspaces in a fresh cluster. Two members open the same conversation at once, exchange a private message and keep separate channel and direct drafts. The owner outside that conversation cannot list or read it. The checks cover duplicate names, keyboard navigation, long names, switching conversations at phone widths, 320- and 390-pixel layouts, scrolling through history, reload, an interrupted permission check, removal between read and display, and rejoining as a viewer and later a member. To run only this walkthrough, use the same command with the test pattern `'^TestTeamBrowserWalkthrough$/Direct'`.

The Search walkthrough uses two accounts, two workspaces and a separate direct conversation. It checks literal matches, exact reply focus, draft retention, cancellation, continuation limits and access removed both during and after a scan. Use the test pattern `'^TestTeamBrowserWalkthrough$/Search'` to run it alone.

## Transfer workspace ownership

Use the team browser. The Mac exercise excludes ownership transfers.
Both people should open **People** in the same workspace. Compare the
full workspace ID and member references through a trusted channel.
People choose their own names and several people may use the same name.

1. As the current owner, choose **Manage ownership**. Select an active
   member, check both references, confirm the comparison and choose
   **Send ownership offer**. A viewer cannot take ownership.
2. Tell the member to open **People → Check ownership offers** within
   24 hours. They can compare the references and choose **Accept ownership**
   or **Decline offer**. Until acceptance, the sender can open **Manage
   ownership** again and choose **Cancel offer**.
3. Check both roles in **People**. Acceptance makes the recipient an
   owner and the sender a member. Other owners keep their access.
   Outstanding invitations from the sender in this workspace are revoked.

Each review lasts at most two minutes. If it expires, check the offer
again. Changing either participant’s name, membership or role cancels
a pending offer. Offer delivery stays inside the team browser.

## Close a team account

Use the team browser. The Mac exercise excludes export and closure.
Export your channel contributions from **People** in each workspace
first. From **Workspaces**, select **Review account closure**. The
review lists any workspace where you are the last active owner.
Cancel this review, [transfer ownership](#transfer-workspace-ownership)
in each listed workspace and wait for acceptance before reviewing
closure again.

To permanently close this account across the server, type `CLOSE` and
activate **Permanently close account** before the review expires.
This ends all sessions and prevents signing back in with the same
identity. Shared work stays available to the team. Read the
[retention details](HTTP.md#close-your-team-account) before confirming.
