import identify from "./identity.js";

const $ = id => document.getElementById(id);
const drafts = new Map();
// Other tabs can invalidate this view, never grant access or send credentials.
const changes = new BroadcastChannel("workngn-team-session");
const view = $("view");
let membership;
let authors = new Map();
let csrf, space, channel, channels, messages, busy = false, generation = 0;

// The server remains the authority on every operation. Never use names,
// invitation references or ticket IDs as grants.
async function post(path, data = {}, stop) {
  const start = generation;
  const headers = { "Content-Type": "application/json" };
  if (path === "session/resume") headers["X-Workngn-Resume"] = "1";
  else if (csrf) headers["X-Workngn-CSRF"] = csrf;
  const timeout = AbortSignal.timeout(16000);
  const res = await fetch("/api/" + path, {
    method: "POST", headers, body: JSON.stringify(data), credentials: "same-origin",
    mode: "same-origin", cache: "no-store", redirect: "error", signal: stop ? AbortSignal.any([timeout, stop]) : timeout,
  });
  if (start !== generation) throw Error("View changed");
  if (!res.ok) throw res.status;
  const result = await res.json();
  if (start !== generation) throw Error("View changed");
  return result;
}

function notice(text = "", failure = false) {
  $("error").hidden = !failure;
  $("error").textContent = failure ? text : "";
  $("status").textContent = failure ? "" : text;
}

async function action(fn) {
  if (busy) return;
  const stamp = ++generation;
  busy = stamp;
  notice();
  try {
    await fn();
  } catch (err) {
    if (stamp !== generation) return;
    if (direct && (err === 403 || !direct.writable)) closeDirect();
    if (err === 403 && space && !await access(stamp)) return;
    notice(err === 403 ? "Access denied. Check your session, role and references." :
      err === 400 ? "Check the fields and try again." :
        "Could not confirm the result. Check the workspace before trying again.", true);
  } finally {
    if (busy === stamp) busy = false;
  }
}

function node(tag, text, className = "") {
  const element = document.createElement(tag);
  element.className = className;
  if (text !== undefined) element.textContent = text;
  return element;
}

function button(text, fn, style = "") {
  const result = node("button", text, style);
  result.type = "button";
  result.onclick = () => action(fn);
  return result;
}

function field(name, caption, max = 512, value = "") {
  const label = node("label", caption);
  const input = node(name === "body" ? "textarea" : "input");
  input.name = name;
  input.value = value;
  input.autocomplete = "off";
  input.spellcheck = false;
  input.maxLength = max;
  input.required = true;
  label.append(input);
  return label;
}

function form(fields, label, submit) {
  const element = node("form");
  element.autocomplete = "off";
  const save = node("button", label, "primary");
  element.append(...fields, save);
  element.onsubmit = event => {
    event.preventDefault();
    const data = Object.fromEntries(new FormData(element));
    action(async () => {
      element.inert = true;
      try { await submit(data); }
      finally { element.inert = false; }
    });
  };
  return element;
}

function screen(title, ...children) {
  direct = null;
  $("refresh").hidden = true;
  channel = null;
  messages = [];
  $("title").textContent = title;
  view.className = "";
  const panel = node("div", undefined, "panel");
  panel.append(...children);
  view.replaceChildren(panel);
  view.scrollTop = 0;
  $("title").focus();
  return panel;
}

function clear() {
  direct = null;
  privateDrafts.clear();
  drafts.clear();
  authors.clear();
  membership = space = channel = null;
  channels = [];
  messages = [];
  $("refresh").hidden = true;
  $("nav").replaceChildren();
  view.replaceChildren();
  notice();
}

async function checkSession(expected, initial = false) {
  const stamp = generation;
  screen("Shared workspace", node("p", "Checking this browser’s session…"));
  try {
    const result = await post("session/resume");
    if (stamp !== generation) return;
    if (!result.csrf || (expected && result.csrf !== expected)) throw 403;
    csrf = result.csrf;
    await choose();
  } catch (error) {
    if (stamp !== generation) return;
    signedOut();
    if (error !== 403) notice("Could not check your session. Check your connection and try again.", true);
    else if (!initial) notice("No matching session. Allow cookies for this site and sign in again.", true);
  }
}

function signedOut() {
  generation++;
  busy = false;
  clear();
  csrf = undefined;
  $("logout").hidden = true;
  const enter = button("Sign in", async () => {
    const at = generation;
    const proof = await identify();
    if (at !== generation) return;
    if (typeof proof !== "string" || !proof) return;
    const result = await post("sign-in", { proof });
    if (!result.csrf) throw 403;
    changes.postMessage(null);
    await checkSession(result.csrf);
  }, "primary");
  enter.disabled = !identify;
  screen("Shared workspace", node("h2", "Work together in one place"),
    node("p", "Use your team’s verified identity to open channels, reply to teammates and review tickets."),
    enter, button("Check session", checkSession),
    node("small", identify ? "Reloading can reopen a current session. Sign out before leaving a shared device." : "Your operator needs to configure sign-in."));
}

async function directory() {
  try { return (await post("workspaces/list")).workspaces; }
  catch (error) {
    if (error === 403) {
      signedOut();
      notice("Session expired. Sign in again.", true);
    }
    throw error;
  }
}

function showChoices(container, entries) {
  // Keep invitation fields and keyboard focus intact during polling.
  const previous = container.querySelectorAll("button");
  const names = new Set(), repeated = new Set();
  for (const entry of entries) {
    if (names.has(entry.name)) repeated.add(entry.name);
    names.add(entry.name);
  }
  if (previous.length && previous.length === entries.length && entries.every((entry, i) =>
    previous[i].value === entry.id && previous[i].dataset.role === entry.role &&
    previous[i].firstChild.textContent === entry.name)) return;
  const focused = container.contains(document.activeElement) && document.activeElement.value;
  const options = entries.map(entry => {
    const option = button(undefined, () => enterSpace(entry.id), "choice");
    option.value = entry.id;
    option.dataset.role = entry.role;
    option.append(node("strong", entry.name), node("span", entry.role));
    if (repeated.has(entry.name)) option.append(node("small", entry.id));
    return option;
  });
  container.replaceChildren(...options);
  if (!options.length) container.append(node("p", "No active memberships yet."));
  if (focused) options.find(item => item.value === focused)?.focus();
}

async function choose() {
  clear();
  $("logout").hidden = false;
  const choices = node("section");
  choices.id = "choices";
  choices.append(node("p", "Loading memberships…"));
  const reference = () => field("workspaceID", "Workspace ID");
  screen("Workspaces", node("h2", "Open a shared workspace"), choices,
    form([node("h3", "Have an invitation?"), reference(), field("inviteID", "Invitation ID")],
      "Review invitation", async data => {
        const invite = await post("invites/read", data);
        screen("Invitation", node("h2", invite.name), node("p", "Your role will be " + invite.role + "."),
          node("small", "Workspace ID · " + data.workspaceID),
          button("Accept invitation", async () => {
            // Consume the preview before sending. Even an uncertain response
            // requires a fresh review and must not leave invitation details up.
            const stamp = generation;
            screen("Workspaces", node("p", "Checking invitation…"));
            try {
              await post("invites/accept", data);
              await enterSpace(data.workspaceID);
            } catch (error) {
              if (stamp === generation) await choose();
              throw error;
            }
          }, "primary"), button("Back", choose));
      }),
    button("Request an invitation", requestInvitation),
    form([node("h3", "Start a team"), field("name", "New workspace name", 120)],
      "Create workspace", async data => {
        const result = await post("workspaces/create", data);
        await enterSpace(result.workspaceID);
      }));
  showChoices(choices, await directory());
}

async function list(kind, workspaceID, channelID, after = "", endpoint = "list") {
  const items = [];
  for (;;) {
    const query = { workspaceID, after, limit: "100" };
    if (channelID) query.channelID = channelID;
    const page = (await post(kind + "/" + endpoint, query))[kind];
    items.push(...page);
    if (page.length < 100) return items;
    after = page.at(-1).id;
  }
}

async function enterSpace(id) {
  const current = (await directory()).find(item => item.id === id);
  if (!current) {
    await choose();
    notice("This workspace is no longer available.", true);
    return;
  }
  const result = await list("channels", id);
  clear();
  membership = current;
  space = id;
  channels = result;
  sidebar();
  if (channels.length) await openChannel(channels[0]);
  else if (membership.role === "owner") newChannel();
  else screen("Channels", node("h2", "No channels yet"), node("p", "An owner can add the first channel."));
}

function sidebar() {
  const nav = $("nav");
  nav.classList.toggle("compact", membership.role !== "owner");
  nav.replaceChildren(node("strong", membership.name + " · " + membership.role, "workspace-name"),
    button("Workspaces", choose), button("Tickets", tickets), button("People", people), button("Direct messages", directList));
  if (direct) nav.lastChild.setAttribute("aria-current", "page");
  if (membership.role === "owner") nav.append(button("+ New channel", newChannel));
  if (!channels.length) return;
  nav.append(node("strong", "Channels"));
  const picker = node("select");
  picker.setAttribute("aria-label", "Switch channel");
  picker.add(new Option("Channels", ""));
  picker.firstChild.disabled = true;
  nav.append(picker);
  for (const entry of channels) {
    const open = button("# " + entry.name, () => openChannel(entry), "channel-link");
    if (channel?.id === entry.id) open.setAttribute("aria-current", "page");
    picker.add(new Option("# " + entry.name, entry.id));
    nav.append(open);
  }
  picker.value = channel?.id || "";
  picker.onchange = () => {
    const target = channels.find(entry => entry.id === picker.value);
    picker.value = channel?.id || "";
    if (target) action(() => openChannel(target));
  };
}

function newChannel() {
  screen("Channels", form([node("h2", "Start a channel"),
    node("p", "Workspace owners can create channels for the whole team."), field("name", "Channel name", 60)],
    "Create channel", async data => {
      const created = await post("channels/create", { workspaceID: space, ...data });
      channels = await list("channels", space);
      await openChannel(created.channel);
    }), node("small", "Workspace ID · " + space));
  sidebar();
}

function usagePanel() {
  const panel = node("div", undefined, "usage");
  const summary = node("div");
  summary.id = "usage-summary";
  summary.hidden = true;
  const toggle = button("View usage", () => summary.hidden ? load() : hide());
  toggle.setAttribute("aria-controls", summary.id);
  toggle.setAttribute("aria-expanded", "false");
  panel.append(toggle, summary);

  function hide() {
    summary.hidden = true;
    summary.replaceChildren();
    toggle.textContent = "View usage";
    toggle.setAttribute("aria-expanded", "false");
  }

  async function load() {
    const refreshing = !summary.hidden;
    const stamp = generation;
    let data;
    try {
      data = await post("workspaces/usage", { workspaceID: space });
    } catch (error) {
      hide();
      if (stamp === generation && error === 403) await choose();
      throw error;
    }
    const { activeSeats, seatLimit } = data;
    const full = seatLimit !== null && activeSeats >= seatLimit;
    const plan = seatLimit === null ? "No plan configured" : data.plan + " · Staging plan";
    const seats = seatLimit === null ? String(activeSeats) : activeSeats + " of " + seatLimit;
    const seatLabel = (seatLimit ?? activeSeats) === 1 ? " seat in use" : " seats in use";
    const counts = node("dl");
    for (const [field, name] of [["channels", "Channels"], ["messages", "Messages"], ["replies", "Replies"], ["tickets", "Tickets"]]) {
      const stat = node("div");
      stat.append(node("dt", name), node("dd", String(data[field])));
      counts.append(stat);
    }
    const update = button("Refresh usage", load);
    summary.replaceChildren(node("h3", plan), node("strong", seats + seatLabel),
      node("p", "Owners, members and viewers each use one seat. Pending invitations do not reserve seats."));
    if (full) summary.append(node("p", "New members cannot join until a seat opens. They can retry a pending invitation before it expires.", "capacity"));
    summary.append(counts, node("small", "Stored records only. Provider usage and charges are separate."), update);
    summary.hidden = false;
    toggle.textContent = "Hide usage";
    toggle.setAttribute("aria-expanded", "true");
    if (refreshing) update.focus();
  }
  return panel;
}

// Names are unverified labels. Use workspace-local IDs for selection and
// distinguish duplicate names without attributing a role to user input.
function memberLabels(members, assignment = false) {
  const labels = new Map(), seen = new Set(), repeated = new Set();
  const key = text => text.normalize("NFKC").toLowerCase();
  for (const { name, id } of members) {
    for (const part of [key(name), id.slice(0, 8)]) {
      if (seen.has(part)) repeated.add(part);
      seen.add(part);
    }
  }
  for (const { id, name, role, self } of members) {
    const short = id.slice(0, 8);
    const reference = repeated.has(short) ? id : short;
    const fallback = role[0].toUpperCase() + role.slice(1) + " " + reference;
    const duplicate = repeated.has(key(name)) || /^(you|unassigned|inactive|former member)(?:$|\s)/.test(key(name));
    const display = !name ? fallback : duplicate ? name + " · " + reference : name;
    labels.set(id, self ? (assignment || !name ? "You" : "You · " + display) : display);
  }
  return labels;
}

function drawMembers(list, members) {
  const labels = memberLabels(members);
  list.replaceChildren(...members.map(member => {
    const row = node("li");
    row.append(node("strong", labels.get(member.id)), node("small", member.role));
    return row;
  }));
}

const roster = () => list("members", space, undefined, "", "directory");

function profile(members) {
  const current = members.find(member => member.self);
  if (!current) throw 403;
  let expectedName = current.name;
  const name = field("name", "Your display name", 120, expectedName);
  name.querySelector("input").required = false;
  const directory = node("ul");
  directory.id = "roster";
  drawMembers(directory, members);
  const editor = form([
    name, node("small", "Visible to everyone in this workspace. Use up to 60 characters. Leave blank to clear. Avoid email addresses or private details."),
  ], "Save name", async data => {
    if (data.name.trim() !== data.name || Array.from(data.name).length > 60) {
      notice("Use up to 60 characters without spaces at either end.", true);
      return;
    }
    try {
      const saved = await post("members/name", { workspaceID: space, name: data.name, expectedName });
      expectedName = saved.name;
    } catch (error) {
      if (error !== 409) throw error;
      const latest = await roster();
      const own = latest.find(member => member.self);
      if (!own) throw 403;
      expectedName = own.name;
      drawMembers(directory, latest);
      notice("Your name changed in another window. Compare your draft with " +
        (own.name ? "the saved name “" + own.name + "”" : "the cleared name") + " before saving again.", true);
      return;
    }
    drawMembers(directory, await roster());
    notice("Display name saved for this workspace.");
  });
  return [editor, node("h3", "Current members"), node("p", "People choose their own names. A display name does not verify identity."), directory];
}

function exportPanel() {
  const section = node("section", undefined, "contributions");
  const label = "Download my contributions";
  const pageSize = 25;
  const maxBytes = 64 * 1024 * 1024;
  const save = node("button", label);
  save.type = "button";
  let controller;
  save.onclick = () => {
    if (controller) return controller.abort();
    action(async () => {
      controller = new AbortController();
      save.textContent = "Cancel download";
      const stamp = generation;
      const cursor = { workspaceID: space, afterChannelID: "", afterMessageID: "", limit: String(pageSize) };
      const parts = [];
      let count = 0, size = 2; // Closing bracket and brace.
      try {
        while (true) {
          notice("Preparing download · " + count + " messages collected");
          const { name, messages } = await post("account/export", cursor, controller.signal);
          if (controller.signal.aborted || stamp !== generation) break;
          const prefix = count === 0 ? '{"name":' + JSON.stringify(name) + ',"messages":[' :
            (messages.length ? "," : "");
          const chunk = new Blob([prefix, messages.map(row => JSON.stringify(row)).join(",")]);
          size += chunk.size;
          if (size > maxBytes) {
            notice("This export exceeds the browser’s 64 MB limit. No file was created.", true);
            return;
          }
          parts.push(chunk);
          count += messages.length;
          if (messages.length < pageSize) break;
          const last = messages.at(-1);
          cursor.afterChannelID = last.channelID;
          cursor.afterMessageID = last.id;
        }

        // Recheck even after a successful last page. Access might have
        // changed while the response was in transit.
        if (controller.signal.aborted || !await access(stamp)) return;
        if (controller.signal.aborted || stamp !== generation) return;
        const file = new Blob([...parts, "]}"], { type: "application/json" });
        const link = node("a");
        link.download = "workngn-contributions.json";
        link.href = URL.createObjectURL(file);
        link.click();
        setTimeout(() => URL.revokeObjectURL(link.href), 1000);
        notice("Download requested · " + count + (count === 1 ? " message" : " messages"));
      } catch (error) {
        if (error === 403) throw error;
        if (stamp === generation) notice("Download interrupted. No file was created. Try again.", true);
      } finally {
        if (controller.signal.aborted && stamp === generation) notice("Download canceled.");
        controller = undefined;
        save.textContent = label;
      }
    });
  };
  section.append(node("h3", "Your contributions"),
    node("p", "Save your display name, posts and replies from “" + membership.name + "” as JSON. Tickets and other people’s messages are excluded."),
    node("small", "Messages load in batches. New posts may be missed while you download. Keep the file private."),
    save);
  return section;
}

function requestInvitation() {
  screen("Request an invitation", form([
    node("h2", "Ask a workspace owner"),
    node("p", "Ask the owner for the workspace ID. A new request replaces your previous request, including one for a different workspace."),
    field("workspaceID", "Workspace ID", 36),
    node("small", "You’ll still review and accept the invitation before joining.")
  ], "Create request", async ({workspaceID}) => {
    const request = await post("invite-requests/create", {workspaceID});
    screen("Invitation request", node("h2", "Share this code privately"),
      node("small", "Workspace ID · " + workspaceID),
      node("p", "Send only the request code to the owner. The code expires by " +
        new Date(request.expiresAt).toLocaleString() + " or when you sign out."),
      node("strong", "Request code"), node("code", request.code, "request-code"),
      node("h3", "Confirm separately"),
      node("p", "Compare this reference with the owner through a different trusted channel. Keep it separate from the code."),
      node("strong", "Confirmation reference"), node("code", request.confirmation, "confirmation"),
      node("small", "Leaving this page hides the code. Create a new request to replace it."),
      button("Back to workspaces", choose),
      button("Revoke request", async () => {
        await post("invite-requests/revoke", {workspaceID, code:request.code});
        await choose();
        notice("Request revoked.");
      }, "danger"));
  }), button("Cancel", choose));
}

function invitationRole() {
  const role = node("label", "Access");
  const select = node("select");
  select.name = "role";
  select.add(new Option("Viewer · Read", "viewer"));
  select.add(new Option("Member · Read and contribute", "member"));
  role.append(select);
  return role;
}

async function reviewRequest({code}) {
  const request = await post("invite-requests/read", {workspaceID:space, code});
  const checked = node("input");
  checked.type = "checkbox";
  checked.required = true;
  const compare = node("label", undefined, "compare-reference");
  compare.append(checked, "I compared the reference with the requester through a separate trusted channel.");
  screen("Review request", node("h2", membership.name), node("small", "Workspace ID · " + space),
    node("p", "This reference identifies the signed-in account for this request. It does not verify a person’s name."),
    node("strong", "Confirmation reference"), node("code", request.confirmation, "confirmation"),
    node("small", "Request expires by " + new Date(request.expiresAt).toLocaleString()),
    form([compare, invitationRole()], "Confirm invitation", async ({role}) => {
      const stamp = generation;
      screen("Review request", node("p", "Creating invitation…"));
      try {
        showInvitation(await post("invite-requests/confirm", {
          workspaceID:space, code, confirmation:request.confirmation, role
        }));
      } catch (error) {
        if (stamp === generation) await people();
        throw error;
      }
    }), button("Cancel", people));
}

function showInvitation(invitation) {
  screen("Invitation created", node("h2", "Send both IDs privately"),
    node("p", "Only the intended recipient can use this invitation. It expires in seven days."),
    node("strong", "Workspace ID"), node("code", space), node("strong", "Invitation ID"), node("code", invitation.inviteID),
    button("Revoke invitation", async () => {
      try {
        await post("invites/revoke", { workspaceID: space, inviteID: invitation.inviteID });
      } catch (error) {
        if (error === 403) await people();
        throw error;
      }
      await people();
      notice("Invitation revoked.");
    }, "danger"), button("Back to people", people));
}

async function people() {
  const panel = screen("People", node("h2", membership.name), ...profile(await roster()), exportPanel());
  sidebar();
  if (membership.role !== "owner") return;
  const recipient = () => [field("recipientIssuer", "Identity issuer"), field("recipientID", "Recipient ID")];
  panel.append(node("h3", "Manage access"),
    node("p", "Share this workspace ID privately. A teammate can use it to request an invitation from Workspaces."),
    node("small", "Workspace ID · " + space, "workspace-reference"), usagePanel(),
    form([field("code", "Request code", 43)], "Review request", reviewRequest),
    form([node("h3", "Invite by identity provider"),
      node("small", "Use this option if you already verified the exact provider and recipient IDs."),
      ...recipient(), invitationRole()], "Create invitation", async data => {
      showInvitation(await post("invites/create", { workspaceID: space, ...data }));
    }));
  panel.append(form([node("h3", "Remove a member"), ...recipient()], "Review removal", data => {
    screen("Remove access", node("h2", "Remove this person?"),
      node("p", data.recipientIssuer + " · " + data.recipientID),
      node("p", "They will lose access to this workspace. Any copies they already have remain with them."),
      button("Remove member", async () => {
        screen("People", node("p", "Removing member…"));
        const stamp = generation;
        try { await post("members/remove", { workspaceID: space, ...data }); }
        finally { if (stamp === generation) await people(); }
        notice("Member removed.");
      }, "danger"), button("Cancel", people));
  }));
}

const statuses = new Map([["backlog", "Backlog"], ["in_progress", "In progress"], ["review", "In review"], ["done", "Done"]]);
const priorities = new Map([["low", "Low"], ["normal", "Normal"], ["high", "High"], ["urgent", "Urgent"]]);

async function assignable() {
  const members = await list("members", space);
  return new Map([["", "Unassigned"], ...memberLabels(members, true)]);
}

function ticketReference(ticket) {
  return ticket.messageID ? "From conversation · " + ticket.id.slice(0, 8) : ticket.id;
}

function assignee(people, id) {
  return people.get(id) ?? "Inactive " + id.slice(0, 8);
}

function ticketFacts(ticket, people) {
  const facts = node("dl", undefined, "ticket-facts");
  for (const [field, value] of [
    ["Status", statuses.get(ticket.status)], ["Priority", priorities.get(ticket.priority)],
    ["Assigned to", assignee(people, ticket.assigneeID)],
  ]) {
    const block = node("div");
    block.append(node("dt", field), node("dd", value));
    facts.append(block);
  }
  return facts;
}

function ticketSelect(name, caption, choices, value, all = false) {
  const label = node("label", caption);
  const select = node("select");
  select.name = name;
  if (all) select.add(new Option("All", "*"));
  for (const [id, text] of choices) select.add(new Option(text, id));
  if (value !== undefined && choices.has(value)) select.value = value;
  label.append(select);
  return label;
}

async function tickets() {
  const items = (await list("tickets", space)).reverse();
  const people = await assignable();
  for (const { assigneeID } of items) people.set(assigneeID, assignee(people, assigneeID));
  const collection = node("section");
  const filters = node("div", undefined, "ticket-filters");
  filters.append(ticketSelect("status", "Status", statuses, undefined, true),
    ticketSelect("priority", "Priority", priorities, undefined, true),
    ticketSelect("assigneeID", "Assigned to", people, undefined, true));
  const controls = [...filters.querySelectorAll("select")];
  const total = node("span");
  total.setAttribute("role", "status");
  function draw() {
    const visible = items.filter(t => controls.every(s => s.value === "*" || t[s.name] === s.value));
    total.textContent = visible.length + " of " + items.length + " tickets";
    collection.replaceChildren();
    for (const ticket of visible) {
      const option = button(undefined, () => readTicket(ticket), "choice");
      option.append(node("strong", ticket.body.slice(0, 120)),
        node("small", ticketReference(ticket)),
        node("small", [statuses.get(ticket.status), priorities.get(ticket.priority),
          assignee(people, ticket.assigneeID)].join(" · ")));
      collection.append(option);
    }
    if (!visible.length) collection.append(node("p", items.length ? "No matching tickets." : "No tickets yet."));
  }
  filters.onchange = draw;
  const summary = node("div", undefined, "filter-summary");
  summary.append(total, button("Clear filters", () => {
    for (const control of controls) control.value = "*";
    draw();
    controls[0].focus();
  }));
  draw();
  const panel = screen("Tickets", node("h2", "Shared tickets"), filters, summary, collection);
  if (membership.role !== "viewer") panel.append(
    form([node("h3", "Create a ticket"), field("ticketID", "Unique ticket ID", 120),
      field("body", "Ticket text", 32768)], "Create ticket", async data => {
      await post("tickets/create", { workspaceID: space, ...data });
      await readTicket({ id: data.ticketID });
    }));
  sidebar();
}

async function activityPanel(target, current, people) {
  const section = node("section", undefined, "ticket-activity");
  section.append(node("h3", "Activity"));
  const events = node("ol");
  const next = button("Show more activity", load);
  section.append(events, next);
  let after = "";
  async function load() {
    const page = await post("tickets/activity", { ...target, after, limit: "10" });
    if (page.version !== current.version) {
      section.replaceChildren(node("p", "This ticket changed. Reload it to see the latest activity."));
      return;
    }
    const items = page.events;
    const firstNew = events.children.length;
    for (const entry of items) {
      const line = node("li");
      const time = node("time", new Date(entry.at).toLocaleString());
      time.dateTime = entry.at;
      line.append(time);
      if (entry.created) line.append(node("strong", "Ticket created"));
      for (const { field, from, to } of entry.changes) {
        const label = field === "assigneeID" ? "Assignment" : field === "priority" ? "Priority" : "Status";
        if (!["assigneeID", "status", "priority"].includes(field)) continue;
        const value = v => field === "assigneeID" ? assignee(people, v) : (field === "status" ? statuses : priorities).get(v);
        line.append(node("div", label + " · " + (entry.created ? value(to) : value(from) + " → " + value(to))));
      }
      events.append(line);
    }
    next.hidden = items.length < 10;
    if (!events.children.length) section.append(node("p", "No recorded activity yet."));
    if (after) {
      const focus = events.children[firstNew] || events.lastElementChild;
      focus.tabIndex = -1;
      focus.focus();
    }
    if (items.length) after = items.at(-1).id;
  }
  await load();
  return section;
}

function triage(ticket, current, people, draft) {
  const target = { workspaceID: space, ticketID: ticket.id };
  const panel = screen("Update details", node("h2", ticketReference(ticket)), node("div", current.body, "text"));
  if (draft) {
    notice("This ticket changed. Compare your draft with the latest details before saving.", true);
    panel.append(node("h3", "Latest saved details"), ticketFacts(current, people), node("h3", "Your draft"));
  }
  const original = draft || current;
  const choices = new Map(people);
  if (!choices.has(current.assigneeID)) choices.set(current.assigneeID, assignee(people, current.assigneeID));
  if (!choices.has(original.assigneeID)) choices.set(original.assigneeID, "Unavailable · choose again");
  const editor = form([
    ticketSelect("status", "Status", statuses, original.status),
    ticketSelect("priority", "Priority", priorities, original.priority),
    ticketSelect("assigneeID", "Assigned to", choices, original.assigneeID),
    node("small", "Names are unverified. Check the member in People before assigning."),
  ], draft ? "Save reviewed details" : "Save details", async data => {
    if (!people.has(data.assigneeID) && data.assigneeID !== current.assigneeID) {
      notice("Choose an active member or clear the assignment.", true);
      return;
    }
    try {
      await post("tickets/triage", { ...target, version: current.version, ...data });
    } catch (error) {
      if (error !== 409) throw error;
      return triage(ticket, await post("tickets/read", target), await assignable(), data);
    }
    await readTicket(ticket);
  });
  editor.className = "triage";
  panel.append(editor, button("Cancel", () => readTicket(ticket)));
  editor.elements.status.focus();
}

async function makeTicket(msg) {
  const origin = channel;
  const source = { workspaceID: space, channelID: origin.id, messageID: msg.id };
  const existing = async () => (await list("tickets", space))
    .find(item => item.channelID === origin.id && item.messageID === msg.id);
  const known = await existing();
  if (known) return readTicket(known);
  const editor = form([field("body", "Ticket text", 32768, msg.body)], "Create ticket", async data => {
    try {
      const { ticket } = await post("tickets/from-message", { ...source, ...data });
      await readTicket(ticket);
    } catch (error) {
      if (error !== 403) throw error;
      const duplicate = await existing();
      if (!duplicate) throw error;
      notice("This message already has a ticket. Your draft has not been saved.", true);
      editor.querySelector(".primary").replaceWith(button("Open existing ticket", () => readTicket(duplicate)));
    }
  });
  screen("New ticket", node("h2", "Review ticket text"), node("p", "Linked to #" + origin.name),
    node("blockquote", msg.body), editor, button("Cancel", () => openChannel(origin, msg.id)));
  sidebar();
}

async function readTicket(ticket) {
  const target = { workspaceID: space, ticketID: ticket.id };
  const current = await post("tickets/read", target);
  const source = ticket.messageID ? await post("tickets/source", target) : null;
  const people = await assignable();
  const activity = await activityPanel(target, current, people);
  const panel = screen("Ticket", node("h2", ticketReference(ticket)), node("div", current.body, "text"), ticketFacts(current, people));
  if (membership.role !== "viewer") {
    const actions = node("div", undefined, "ticket-actions");
    actions.append(button("Update details", () => triage(ticket, current, people)),
      button("Edit ticket", () => editTicket(ticket, current, people)));
    panel.append(actions);
  }
  if (source) {
    const context = node("section");
    context.append(node("h3", "From #" + source.channel.name));
    if (source.message.id !== source.root.id) context.append(node("p", source.root.body));
    context.append(node("blockquote", source.message.body), button("Open conversation",
      () => openChannel(source.channel, source.message.id)));
    panel.append(context);
  }
  const reload = button("Reload ticket", async () => {
    // Keep the saved version visible, but never offer its actions while
    // the replacement ticket and its activity are still loading.
    const controls = panel.querySelectorAll("button:enabled");
    for (const control of controls) control.disabled = true;
    panel.setAttribute("aria-busy", "true");
    notice("Reloading ticket…");
    try {
      await readTicket(ticket);
      notice();
    } finally {
      if (panel.isConnected) {
        panel.removeAttribute("aria-busy");
        for (const control of controls) control.disabled = false;
        if (document.activeElement === document.body) reload.focus();
      }
    }
  });
  panel.append(activity, reload, button("All tickets", tickets));
  sidebar();
}

function editTicket(ticket, current, people, draft = current.body, conflict = false) {
  const target = { workspaceID: space, ticketID: ticket.id };
  const panel = screen("Edit ticket", node("h2", ticketReference(ticket)));
  if (conflict) {
    notice("This ticket changed. Compare both versions before saving again.", true);
    panel.append(node("h3", "Latest saved text"), node("div", current.body, "text"), ticketFacts(current, people));
  }
  const editor = form([field("body", conflict ? "Your draft" : "Ticket text", 32768, draft)],
    conflict ? "Save reviewed changes" : "Save changes", async data => {
      try {
        await post("tickets/edit", { ...target, ...data, version: current.version });
      } catch (error) {
        if (error !== 409) throw error;
        return editTicket(ticket, await post("tickets/read", target), await assignable(), data.body, true);
      }
      await readTicket(ticket);
    });
  panel.append(editor, button("Cancel", () => readTicket(ticket)));
  editor.elements.body.focus();
}

// Direct messages never enter the channel history, replies or ticket controls.
// Keep drafts bound to a specific conversation, not a mutable name or account.
const privateDrafts = new Map();
let direct = null;

async function directPages(kind, conversationID, after = "") {
  const rows = [];
  for (;;) {
    const query = { workspaceID: space, after, limit: "100" };
    if (conversationID) query.conversationID = conversationID;
    const result = await post("direct/" + kind, query);
    const page = kind === "list" ? result.conversations : result.messages;
    rows.push(...page);
    if (page.length < 100) return rows;
    after = page.at(-1).id;
  }
}

function closeDirect() {
  privateDrafts.clear();
  screen("Direct messages", node("p", "This conversation is unavailable. Check access before reopening it."),
    button("Back to direct messages", directList));
  sidebar();
}

async function directList() {
  const panel = screen("Direct messages", node("h2", "Choose a teammate"),
    node("p", "Only the two participants can open a conversation here. Messages are stored on the server. Names are unverified. Compare member references with your teammate before sending."));
  direct = { panel };
  sidebar();
  $("refresh").hidden = false;
  await refreshDirect(direct);
}

async function openDirect(memberID, existing) {
  const entry = existing || await post("direct/open", { workspaceID: space, memberID });
  if (entry.memberID !== memberID || !entry.id) throw 403;
  screen("Direct messages");
  direct = { id: entry.id, memberID, rows: [] };
  sidebar();
  $("refresh").hidden = false;
  await refreshDirect(direct);
  if (direct?.writable) $("composer").elements.body.focus();
}

function drawDirectList(chat, members, conversations, labels) {
  const peers = members.filter(m => !m.self);
  const items = node("section", undefined, "direct-choices");
  chat.current = new Map(conversations.map(c => [c.memberID, c]));
  const current = document.activeElement.dataset.peer;
  items.append(node("small", "Your member reference · " + members.find(m => m.self).id));
  for (const resume of [true, false]) {
    const choices = peers.filter(member => resume ? chat.current.has(member.id) :
      !chat.current.has(member.id) && member.role !== "viewer" && membership.role !== "viewer");
    if (!choices.length) continue;
    items.append(node("h3", resume ? "Conversations" : "Start a conversation"));
    for (const peer of choices) {
      const open = button(undefined, () => openDirect(peer.id, chat.current.get(peer.id)), "choice");
      open.dataset.peer = peer.id;
      open.append(node("strong", labels.get(peer.id)), node("span", peer.role),
        node("small", "Member reference · " + peer.id));
      items.append(open);
    }
  }
  if (!items.querySelector("button")) items.append(node("p", membership.role === "viewer" ?
    "No conversations to read. Viewers cannot start or send direct messages." : "No teammates available. A member or owner can join you here."));
  const previous = chat.panel.querySelector(".direct-choices");
  if (previous?.isEqualNode(items)) return;
  if (previous) previous.replaceWith(items);
  else chat.panel.append(items);
  if (current) {
    const next = [...items.querySelectorAll("button")].find(el => el.dataset.peer === current);
    (next || $("title")).focus({preventScroll:true});
  }
}

function drawDirectChat(chat, peer, labels, changed) {
  const name = labels.get(peer.id);
  const canWrite = membership.role !== "viewer" && peer.role !== "viewer";
  if (!$("messages")) {
    const recipient = node("div", undefined, "recipient");
    const who = node("strong");
    who.id = "recipient";
    recipient.append(who, node("small", "Member reference · " + peer.id));
    const history = node("div");
    history.id = "messages";
    history.tabIndex = 0;
    history.setAttribute("role", "region");
    history.setAttribute("aria-label", "Direct messages");
    view.className = "chat";
    view.replaceChildren(recipient, history);
  }
  $("recipient").textContent = "Direct message with " + name;
  const history = $("messages");
  if (changed || chat.name !== name) {
    const bottom = history.scrollHeight - history.scrollTop - history.clientHeight < 6;
    const top = history.scrollTop;
    history.replaceChildren(...chat.rows.map(msg => {
      const article = node("article", undefined, "message");
      article.append(node("strong", msg.authorID === peer.id ? name : "You"),
        node("small", " · " + new Date(msg.createdAt).toLocaleString()), node("p", msg.body));
      return article;
    }));
    if (!chat.rows.length) history.append(node("p", "No direct messages yet.", "empty"));
    history.scrollTop = bottom ? history.scrollHeight : top;
    chat.name = name;
  }
  if (chat.writable === canWrite) return;
  chat.writable = canWrite;
  $("composer")?.remove();
  if (!canWrite) {
    privateDrafts.delete(chat.id);
    const explanation = node("p", "Read only. Both people need a member or owner role to send messages.", "empty");
    explanation.id = "composer";
    view.append(explanation);
    return;
  }
  const submit = form([field("body", "Private message", 16000, privateDrafts.get(chat.id))],
    "Send direct message", async data => {
      if (direct !== chat || !chat.writable) return;
      await post("direct/send", { workspaceID: space, conversationID: chat.id, body: data.body });
      privateDrafts.delete(chat.id);
      submit.elements.body.value = "";
      await refresh();
      if (submit.isConnected) {
        submit.inert = false;
        submit.elements.body.focus();
      }
    });
  submit.id = "composer";
  submit.elements.body.oninput = event => privateDrafts.set(chat.id, event.target.value);
  submit.elements.body.onkeydown = event => {
    if (event.key !== "Enter" || event.shiftKey || event.isComposing) return;
    event.preventDefault();
    submit.requestSubmit();
  };
  view.append(submit);
}

async function refreshDirect(chat) {
  const received = chat.id ? await directPages("messages", chat.id, chat.rows.at(-1)?.id) : [];
  const members = await roster();
  const labels = memberLabels(members);
  // Recheck both participants after paging, before displaying any new text.
  const visible = await directPages("list");
  if (direct !== chat) return;
  const live = new Set(visible.map(c => c.id));
  for (const key of privateDrafts.keys()) if (!live.has(key)) privateDrafts.delete(key);
  const self = members.find(m => m.self);
  if (!self || self.role !== membership.role) throw 403;
  if (!chat.id) return drawDirectList(chat, members, visible, labels);
  const peer = members.find(m => m.id === chat.memberID && !m.self);
  if (!peer ||
      !visible.some(c => c.id === chat.id && c.memberID === peer.id) ||
      received.some(m => m.authorID !== peer.id && m.authorID !== self.id)) throw 403;
  chat.rows.push(...received);
  drawDirectChat(chat, peer, labels, received.length > 0);
}

function drawMessages() {
  const history = $("messages");
  const wasAtBottom = history.scrollHeight - history.scrollTop - history.clientHeight < 6;
  const top = history.scrollTop;
  const focused = history.contains(document.activeElement) ? document.activeElement.id : "";
  const replies = new Map();
  for (const msg of messages) {
    if (!replies.has(msg.parentID)) replies.set(msg.parentID, []);
    replies.get(msg.parentID).push(msg);
  }
  function line(msg) {
    const article = node("article", undefined, msg.parentID ? "reply" : "message");
    article.id = "message-" + msg.id;
    article.append(node("strong", authors.get(msg.authorID) || "Former member"),
      node("small", " · " + new Date(msg.createdAt).toLocaleString()), node("p", msg.body));
    if (membership.role !== "viewer") {
      const create = button("Make ticket", () => makeTicket(msg));
      create.id = "make-" + msg.id;
      article.append(create);
    }
    return article;
  }
  const roots = replies.get("") || [];
  history.replaceChildren(...roots.map(msg => {
    const article = line(msg);
    const replyButton = button("Reply", () => composer(msg));
    replyButton.id = "reply-" + msg.id;
    if (membership.role !== "viewer") article.append(replyButton);
    for (const reply of replies.get(msg.id) || []) article.append(line(reply));
    return article;
  }));
  if (!roots.length) history.append(node("p", "Start the conversation.", "empty"));
  if (focused) $(focused)?.focus({ preventScroll:true });
  history.scrollTop = wasAtBottom ? history.scrollHeight : top;
}

function composer(parent) {
  const label = parent ? "Reply in thread" : "Message #" + channel.name;
  const old = $("composer");
  const key = channel.id + "/" + (parent?.id || "");
  const submit = form([field("body", label, 16000, drafts.get(key))], parent ? "Send reply" : "Send", async data => {
    await post("messages/create", { workspaceID: space, channelID: channel.id, parentID: parent?.id || "", ...data });
    drafts.delete(key);
    composer();
    await refresh();
    $("composer")?.elements.body.focus();
  });
  submit.id = "composer";
  submit.elements.body.oninput = event => drafts.set(key, event.target.value);
  submit.elements.body.onkeydown = event => {
    if (event.key !== "Enter" || event.shiftKey || event.isComposing) return;
    event.preventDefault();
    submit.requestSubmit();
  };
  if (parent) {
    submit.prepend(node("blockquote", parent.body), button("Cancel reply", () => composer()));
  }
  if (old) old.replaceWith(submit);
  else view.append(submit);
  submit.elements.body.focus();
}

async function openChannel(entry, targetID) {
  const result = await list("messages", space, entry.id);
  authors = memberLabels(await roster());
  screen("# " + entry.name);
  $("refresh").hidden = false;
  channel = entry;
  messages = result;
  view.className = "chat";
  const history = node("div");
  history.id = "messages";
  history.tabIndex = 0;
  history.setAttribute("role", "region");
  history.setAttribute("aria-label", "Messages");
  view.replaceChildren(history);
  if (membership.role !== "viewer") composer();
  sidebar();
  drawMessages();
  const target = targetID && $("message-" + targetID);
  if (target) {
    target.tabIndex = -1;
    target.focus();
    target.scrollIntoView({ block: "center" });
  }
}

async function access(stamp) {
  if (stamp !== generation) return false;
  try {
    await post("channels/list", { workspaceID: space, after: "", limit: "1" });
    return stamp === generation;
  } catch {
    if (stamp === generation) {
      try { await choose(); } catch { return false; }
      notice("Workspace access could not be verified. Open a workspace you can access or sign in again.", true);
    }
    return false;
  }
}

async function refresh() {
  if (!space) return;
  const stamp = generation;
  try {
    const latest = (await directory()).find(item => item.id === space);
    if (stamp !== generation) return;
    if (!latest || latest.role !== membership.role) {
      await choose();
      notice("Workspace access could not be verified. Check your current memberships.", true);
      return;
    }
    const added = await list("channels", space, undefined, channels.at(-1)?.id);
    if (direct) await refreshDirect(direct);
    const received = channel ? await list("messages", space, channel.id, messages.at(-1)?.id) : [];
    const active = channel || $("roster") ? await roster() : null;
    if (stamp !== generation) return;
    if (active && $("roster")) drawMembers($("roster"), active);
    let renamed = false;
    if (active && channel) {
      const updated = memberLabels(active);
      renamed = updated.size !== authors.size || [...updated].some(([id, label]) => authors.get(id) !== label);
      authors = updated;
    }
    if (added.length) { channels.push(...added); sidebar(); }
    if (received.length || renamed) { messages.push(...received); drawMessages(); }
  } catch {
    if (stamp === generation && direct) closeDirect();
    if (await access(stamp)) notice("Could not refresh the workspace. Try again.", true);
  }
}

$("refresh").onclick = () => action(refresh);
$("logout").onclick = () => action(async () => {
  const stamp = generation;
  try { await post("sign-out"); }
  catch {
    if (stamp !== generation) return;
    signedOut();
    notice("Could not confirm sign-out. Reloading may reopen this session. Check the session and sign out again before leaving.", true);
    return;
  }
  changes.postMessage(null);
  signedOut();
});
let updating = false;
async function sync() {
  const choices = $("choices");
  if (busy || updating || (!space && !choices) || document.hidden) return;
  updating = true;
  const stamp = generation;
  try {
    if (choices) showChoices(choices, await directory());
    else await refresh();
  } catch {
    if (stamp === generation) {
      choices?.replaceChildren();
      notice("Could not verify memberships. Please try again.", true);
    }
  }
  finally { updating = false; }
}
setInterval(sync, 4000);
document.addEventListener("visibilitychange", sync);
changes.onmessage = () => {
  signedOut();
  notice("Another tab changed the session. Check the current session or sign in.");
};
window.addEventListener("pagehide", signedOut);
window.addEventListener("pageshow", event => {
  if (event.persisted) action(() => checkSession(undefined, true));
});
action(() => checkSession(undefined, true));
