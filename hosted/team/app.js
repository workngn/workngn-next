import identify from "./identity.js";

const $ = id => document.getElementById(id);
const drafts = new Map();
// Other tabs can invalidate this view, never grant access or send credentials.
const changes = new BroadcastChannel("workngn-team-session");
const view = $("view");
const localMac = Boolean(window.webkit?.messageHandlers?.workngnLocalTeam);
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

// The same small set of line icons as the personal workspace. This staging
// client runs on its own origin and never loads an external asset.
const symbols = {
  at: "M16 12a4 4 0 1 1-8 0 4 4 0 1 1 8 0M16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8",
  search: "M17 17l5 5M19 11a8 8 0 1 1-16 0 8 8 0 0 1 16 0",
  board: "M3 4h4v16H3zM10 4h4v10h-4zM17 4h4v13h-4z",
  list: "M4 6h1m3 0h12M4 12h1m3 0h12M4 18h1m3 0h12",
  plus: "M5 12h14M12 5v14",
  refresh: "M20 11a8 8 0 1 0-2 6m2-13v7h-7",
  hash: "M5 8h16M3 16h16M10 3 6 21M18 3l-4 18",
  project: "M2 7q0-2 2-2h5l2 2h9q2 0 2 2v9q0 2-2 2H4q-2 0-2-2ZM2 10h20",
  ticket: "M5 4h14q2 0 2 2v4a2 2 0 0 0 0 4v4q0 2-2 2H5q-2 0-2-2v-4a2 2 0 0 0 0-4V6q0-2 2-2ZM8 12l3 3 5-6",
  thread: "M7 17H5q-2 0-2-2V6q0-2 2-2h14q2 0 2 2v9q0 2-2 2h-7l-5 4zM8 9h8m-8 4h4",
  send: "M3 3l19 9-19 9 3-9zM6 12h15",
  arrow: "M4 12h16m-6-6 6 6-6 6",
  person: "M5 21a7 7 0 0 1 14 0M16 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0",
};

function icon(name) {
  const image = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  const path = document.createElementNS(image.namespaceURI, "path");
  image.setAttribute("viewBox", "0 0 24 24");
  image.setAttribute("aria-hidden", "true");
  image.setAttribute("class", "icon");
  path.setAttribute("d", symbols[name]);
  image.append(path);
  return image;
}

function avatar(name, id) {
  const base = name.split(" · ")[0].replace(/^(Owner|Member|Viewer) [a-f\d-]{8,}$/, "$1");
  const initials = base.trim().split(/\s+/).slice(0,2).map(w => Array.from(w)[0]).join("");
  const tone = base === "You" ? 0 : 1 + Array.from(id).reduce((sum, c) => sum + c.codePointAt(0), 0) % 4;
  const mark = node("span", initials.toUpperCase(), "avatar tone-" + tone);
  mark.setAttribute("aria-hidden", "true");
  return mark;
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
  closeSearch();
  $("search").hidden = true;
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
  closeSearch();
  $("search").hidden = true;
  ticketView = undefined;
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

async function reviewClosure() {
  const review = await post("account/review");
  const panel = screen("Close account", node("h2", "Permanently close your team account"),
    node("p", "You’ll leave all your workspaces (" + review.memberships +
      ") on this server. All your sessions will end. You can’t sign back in with this identity."),
    node("h3", "What stays"),
    node("p", "Shared messages, tickets, assignments and history remain. Direct conversations become inaccessible, but their records remain. The server keeps your identity reference to prevent reopening. Records and backups have no automatic deletion deadline."),
    node("p", "Your sign-in provider and personal workspace are unaffected. To download your channel contributions first, open People in each workspace."),
    button("Cancel", choose));
  panel.id = "closure";
  if (review.blocking.length) {
    panel.append(node("h3", "You’re the only owner"),
      node("p", "Open People in each workspace below and choose Manage ownership. Transfer to an active member, wait for acceptance, then review closure again."));
    for (const entry of review.blocking) panel.append(node("strong", entry.name), node("small", entry.id));
    return;
  }

  const label = field("phrase", "Type CLOSE to confirm");
  const input = label.querySelector("input");
  const close = button("Permanently close account", async () => {
    if (input.value !== "CLOSE" || !panel.isConnected) return;
    const stamp = generation;
    screen("Close account", node("p", "Checking account status…"));
    try {
      await post("account/close", { confirmation:review.confirmation, phrase:input.value });
    } catch (error) {
      if (stamp !== generation) return;
      if (error === 403 || error === 409) {
        await choose();
        notice("Confirmation expired or access changed. Review account closure again.", true);
      } else {
        signedOut();
        notice("Could not confirm closure. Check your session before trying again.", true);
      }
      return;
    }
    changes.postMessage(null);
    signedOut();
    notice("Team account closed. Shared work remains available to your team.");
  }, "danger");
  close.disabled = true;
  input.oninput = () => { close.disabled = input.value !== "CLOSE"; };
  panel.append(node("small", "Confirmation expires at " + new Date(review.expiresAt).toLocaleTimeString() + "."),
    label, close);
}

async function choose() {
  clear();
  $("logout").hidden = false;
  const choices = node("section");
  choices.id = "choices";
  choices.append(node("p", "Loading memberships…"));
  const reference = () => field("workspaceID", "Workspace ID");
  const close = button("Review account closure", reviewClosure, "danger");
  close.disabled = true;
  screen("Workspaces", node("h2", "Open a shared workspace"), choices,
    form([node("h3", "Have an invitation?"), reference(), field("inviteID", "Invitation ID")],
      "Review invitation", reviewInvitation),
    button("Request an invitation", requestInvitation),
    form([node("h3", "Start a team"), field("name", "New workspace name", 120)],
      "Create workspace", async data => {
        const result = await post("workspaces/create", data);
        await enterSpace(result.workspaceID);
      }),
    // The local Mac transport deliberately excludes account operations.
    ...(localMac ? [] : [close]));
  showChoices(choices, await directory());
  close.disabled = false;
}

async function reviewInvitation(data, afterDenial = false) {
  const stamp = generation;
  screen("Invitation", node("p", "Checking invitation…"));
  let invite;
  try {
    invite = await post("invites/read", data);
  } catch (error) {
    if (stamp !== generation) return;
    await choose();
    notice(error === 403 ? "Access denied. Check your account and both IDs, or ask the owner for a new invitation." :
      "Could not check the invitation. Review it again when you’re connected.", true);
    return;
  }
  // A denial alone says nothing about capacity. Only a fresh, authorized
  // preview can show that the same invitation was still pending.
  if (afterDenial) {
    screen("Invitation", node("h2", "You haven’t joined yet"),
      node("p", "Your invitation is still pending. The workspace may be full."),
      node("p", "Ask the owner to check People → View usage. When a seat opens, review this invitation again before it expires."),
      button("Review invitation again", () => reviewInvitation(data), "primary"),
      button("Back to workspaces", choose));
    return;
  }
  screen("Invitation", node("h2", invite.name), node("p", "Your role will be " + invite.role + "."),
    node("small", "Workspace ID · " + data.workspaceID),
    node("p", "This invitation does not reserve a seat. The workspace checks for room when you accept."),
    button("Accept invitation", () => acceptInvitation(data), "primary"), button("Back", choose));
}

async function acceptInvitation(data) {
  // Consume the preview before sending. Never repeat an uncertain acceptance.
  const stamp = generation;
  screen("Workspaces", node("p", "Checking invitation…"));
  try {
    await post("invites/accept", data);
  } catch (error) {
    if (stamp !== generation) return;
    if (error === 403) return reviewInvitation(data, true);
    await choose();
    notice("Could not confirm whether you joined. Check your workspaces before reviewing the invitation again.", true);
    return;
  }
  try {
    await enterSpace(data.workspaceID);
  } catch (error) {
    if (stamp === generation) await choose();
    throw error;
  }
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
  const switcher = button(undefined, choose, "workspace-switch");
  switcher.setAttribute("aria-label", "Workspaces");
  switcher.setAttribute("aria-description", membership.name + " · " + membership.role);
  switcher.title = membership.name + " · " + membership.role + " · Switch workspace";
  const context = node("span");
  context.append(node("strong", membership.name), node("small", membership.role));
  switcher.append(icon("project"), context, icon("arrow"));
  function destination(name, symbol, fn, compact = name) {
    const link = button(undefined, fn, "destination");
    link.setAttribute("aria-label", name);
    link.append(icon(symbol), node("span", name.replace(/^\+ /, "")), node("span", compact, "mobile"));
    if (name === $("title").textContent || (name === "Direct messages" && direct)) link.setAttribute("aria-current","page");
    return link;
  }
  nav.replaceChildren(switcher, destination("Tickets","ticket",tickets),
    destination("Mentions","at",mentions), destination("People","person",people), destination("Direct messages","thread",directList,"DMs"));
  const heading = node("strong", "Channels", "channels-title");
  nav.append(heading);
  if (membership.role === "owner") {
    const add = destination("+ New channel", "plus", newChannel, "New");
    add.classList.add("new-channel");
    add.title = "New channel";
    nav.append(add);
  }
  if (!channels.length) return;
  const control = node("label", undefined, "channel-switch");
  control.append(icon("hash"), node("span", "Channels"));
  if (channel) control.classList.add("active");
  const picker = node("select");
  picker.setAttribute("aria-label", "Switch channel");
  picker.add(new Option("Channels", ""));
  picker.firstChild.disabled = true;
  control.append(picker);
  nav.append(control);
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

// The optional staging exercise has two fixed plans. Current usage always
// comes from the server, including after a cancellation or failed renewal.
const testPlans = [["Test 3", 3], ["Test 8", 8]];

function seatCount(count) {
  return count + (count === 1 ? " seat" : " seats");
}

function seatCapacity({activeSeats, seatLimit, simulation}) {
  const remaining = seatLimit - activeSeats;
  if (remaining > 0) {
    return node("p", seatCount(remaining) + " available · Invitees can join", "availability");
  }
  const reason = remaining === 0 ? "All seats in use" : seatCount(-remaining) + " over the limit";
  let next = "Current members keep access.";
  if (simulation?.status === "failed") {
    next = "Ask the staging operator to check the failed renewal, then refresh usage.";
  } else if (simulation) {
    const larger = testPlans.find(([, limit]) => limit > activeSeats);
    next = larger ? "Ask the staging operator about " + larger[0] + ", then refresh usage." :
      "Neither test plan has room for another person.";
  }
  const warning = node("p", undefined, "capacity");
  warning.append(node("b", "New joins blocked · " + reason),
    next + " When a seat opens, invitees can retry an unexpired invitation.");
  return warning;
}

function planComparison(activeSeats) {
  const section = node("section", undefined, "plan-comparison");
  const table = node("table");
  table.setAttribute("aria-label", "Seat limits for this team");
  const header = table.createTHead().insertRow();
  header.append(node("th", "Plan"), node("th", "Limit"), node("th", "New joins"));
  const body = table.createTBody();
  for (const [plan, limit] of [...testPlans, ["Cancelled", 1]]) {
    const remaining = limit - activeSeats;
    const row = body.insertRow();
    row.append(node("th", plan), node("td", String(limit)),
      node("td", remaining > 0 ? seatCount(remaining) + " available" : "Blocked"));
  }
  section.append(node("h4", "If the plan changes"),
    node("p", "Everyone keeps their access, roles and work, even above the limit."),
    table, node("small", "A failed renewal or refund also sets the limit to one seat."));
  return section;
}

function usagePanel() {
  const panel = node("div", undefined, "usage");
  const summary = node("div");
  summary.id = "usage-summary";
  summary.hidden = true;
  const toggle = node("button", "View usage");
  toggle.type = "button";
  // Hiding private details must also work while a refresh is in flight.
  toggle.onclick = () => summary.hidden ? action(load) : hide();
  toggle.setAttribute("aria-controls", summary.id);
  toggle.setAttribute("aria-expanded", "false");
  const update = button("Refresh usage", load);
  update.hidden = true;
  const actions = node("div", undefined, "usage-actions");
  actions.append(toggle, update);
  panel.append(actions, summary);

  function hide() {
    if (document.activeElement === update) toggle.focus();
    update.hidden = true;
    summary.hidden = true;
    summary.replaceChildren();
    toggle.textContent = "View usage";
    toggle.setAttribute("aria-expanded", "false");
  }

  async function load() {
    const stamp = generation;
    const overview = node("div", undefined, "seat-overview");
    overview.setAttribute("role", "status");
    overview.append(node("p", "Checking usage…"));
    summary.replaceChildren(overview);
    summary.hidden = false;
    toggle.textContent = "Hide usage";
    toggle.setAttribute("aria-expanded", "true");
    let data;
    try {
      data = await post("workspaces/usage", { workspaceID: space });
    } catch (error) {
      if (stamp !== generation) return;
      if (error === 403) {
        await choose();
        throw error;
      }
      if (!summary.hidden) {
        hide();
        notice("Could not check usage. Choose View usage to try again.", true);
      }
      return;
    }
    if (summary.hidden) return;
    const { activeSeats, seatLimit, simulation } = data;
    const labels = {paid:"Paid", failed:"Failed", refunded:"Refunded", cancelled:"Cancelled"};
    let plan = seatLimit === null ? "No plan configured" : data.plan + " · Staging plan";
    if (simulation) {
      plan = "Simulation · " + labels[simulation.status];
      if (simulation.status === "paid") plan += " · " + data.plan;
    }
    let seats = seatCount(activeSeats) + " in use";
    if (seatLimit !== null) {
      seats = activeSeats > seatLimit ? seats + " · Limit " + seatLimit :
        activeSeats + " of " + seatCount(seatLimit) + " in use";
    }
    const counts = node("dl");
    for (const [field, name] of [["channels", "Channels"], ["messages", "Messages"], ["replies", "Replies"], ["tickets", "Tickets"]]) {
      const stat = node("div");
      stat.append(node("dt", name), node("dd", String(data[field])));
      counts.append(stat);
    }
    const heading = node("div", undefined, "usage-heading");
    heading.append(node("h3", plan), node("small", "Checked " + new Date().toLocaleTimeString()));
    overview.replaceChildren(heading, node("strong", seats));
    if (seatLimit !== null) overview.append(seatCapacity(data));
    summary.append(node("p", "Owners, members and viewers each use one seat. Pending invitations do not reserve seats."));
    if (simulation) {
      summary.append(planComparison(activeSeats));
      const recent = node("section", undefined, "simulated-invoices");
      recent.append(node("h4", "Test invoices"), node("small", "Synthetic events only. No payment is collected."));
      if (simulation.status === "cancelled") recent.append(node("p", "Cancellation leaves earlier invoices unchanged."));
      const entries = node("ul");
      for (const invoice of simulation.invoices) {
        const row = node("li");
        row.append(node("span", invoice.id + " · " + invoice.plan), node("b", labels[invoice.status]));
        entries.append(row);
      }
      recent.append(entries, node("small", "Up to five test invoices, most recently updated first."));
      summary.append(recent);
    }
    summary.append(counts, node("small", "Stored records only. Model usage is excluded."));
    update.hidden = false;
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

function invitationSeats() {
  const panel = node("div", undefined, "invitation-seats");
  const status = node("div");
  status.setAttribute("role", "status");
  panel.append(status, button("Check seats again", check));

  async function check() {
    const stamp = generation;
    status.replaceChildren(node("p", "Checking seats…"));
    try {
      const {seatAvailable} = await post("workspaces/usage", {workspaceID:space, scope:"seats"});
      if (typeof seatAvailable !== "boolean") throw Error("Missing seat availability");
      status.replaceChildren(node("h3", seatAvailable ? "A seat is available" : "New joins blocked"),
        node("p", seatAvailable ? "Invitations do not reserve seats. The workspace checks again when someone accepts." :
          "Check People → View usage. When a seat opens, ask the recipient to review the same invitation if it’s still valid."));
    } catch (error) {
      if (stamp !== generation) return;
      if (error === 403) {
        await choose();
        throw error;
      }
      status.replaceChildren(node("h3", "Could not check seats"),
        node("p", "Check again before asking someone to join."));
    }
  }
  return {panel, check};
}

async function reviewRequest({code}) {
  const request = await post("invite-requests/read", {workspaceID:space, code});
  const checked = node("input");
  checked.type = "checkbox";
  checked.required = true;
  const compare = node("label", undefined, "compare-reference");
  compare.append(checked, "I compared the reference with the requester through a separate trusted channel.");
  const seats = invitationSeats();
  screen("Review request", node("h2", membership.name), node("small", "Workspace ID · " + space),
    node("p", "This reference identifies the signed-in account for this request. It does not verify a person’s name."),
    node("strong", "Confirmation reference"), node("code", request.confirmation, "confirmation"),
    node("small", "Request expires by " + new Date(request.expiresAt).toLocaleString()), seats.panel,
    form([compare, invitationRole()], "Confirm invitation", async ({role}) => {
      const stamp = generation;
      screen("Review request", node("p", "Creating invitation…"));
      let invitation;
      try {
        invitation = await post("invite-requests/confirm", {
          workspaceID:space, code, confirmation:request.confirmation, role
        });
      } catch (error) {
        if (stamp === generation) await people();
        throw error;
      }
      return showInvitation(invitation);
    }), button("Cancel", people));
  return seats.check();
}

function showInvitation(invitation) {
  const seats = invitationSeats();
  screen("Invitation created", node("h2", "Send both IDs privately"),
    node("p", "Only the intended recipient can use this invitation. It expires in seven days."), seats.panel,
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
  return seats.check();
}

async function ownership(memberID = "") {
  const workspaceID = space;
  const review = await post("ownership/review", { workspaceID, memberID });
  const panel = screen("Workspace ownership", node("h2", membership.name),
    node("small", "Workspace ID · " + workspaceID), button("Back to people", people));
  if (review.state === "none" || review.state === "busy") {
    panel.append(node("p", review.state === "busy" ? "Another owner has a pending offer." : "No pending offer for you."),
      button("Check again", () => ownership()));
    return;
  }
  if (review.state === "choose") {
    const candidates = (await roster()).filter(member => !member.self && member.role === "member");
    if (!candidates.length) {
      panel.append(node("p", "Invite a member first. A viewer cannot take ownership."));
      return;
    }
    panel.append(node("h3", "Choose a new owner"),
      node("p", "Choose an active member. You’ll stay an owner until they accept. The offer expires in 24 hours."));
    const labels = memberLabels(candidates);
    for (const member of candidates) {
      const choice = button(undefined, () => ownership(member.id), "choice");
      choice.append(node("strong", labels.get(member.id)), node("span", "Review"), node("small", member.id));
      panel.append(choice);
    }
    return;
  }

  const incoming = review.state === "incoming";
  const outgoing = review.state === "outgoing";
  const expires = date => new Date(date).toLocaleString();
  const identity = (role, name, id) => {
    const card = node("section", undefined, "contributions");
    card.append(node("strong", role), node("bdi", name || "No display name"), node("code", id));
    return card;
  };
  panel.append(node("h3", incoming ? "Accept ownership?" : outgoing ? "Waiting for acceptance" : "Offer ownership?"),
    identity(incoming ? "Current owner" : "Current owner · You", review.ownerName, review.ownerID),
    identity(incoming ? "Proposed owner · You" : "Proposed owner", review.memberName, review.memberID),
    node("p", "On acceptance, the new owner can manage access and invite people. The current owner becomes a member and their outstanding invitations are revoked. Other owners keep their roles."),
    node("small", (review.expiresAt ? "Offer expires " + expires(review.expiresAt) + ". " : "Offer valid for 24 hours. ") +
      "Confirm this review by " + expires(review.confirmBefore) + "."));

  async function decide(operation, message) {
    const stamp = generation;
    screen("Workspace ownership", node("p", "Checking the transfer…"));
    try {
      await post("ownership/" + operation, { workspaceID, confirmation:review.confirmation });
    } catch (error) {
      if (stamp !== generation) return;
      await choose();
      notice(error === 403 ? "Review expired or access changed. Check ownership in People again." :
        "Could not confirm the transfer. Check ownership before trying again.", true);
      return;
    }
    if (operation === "accept") membership.role = "owner";
    await people();
    notice(message);
  }

  if (!outgoing) {
    const checked = node("input");
    checked.type = "checkbox";
    const compare = node("label", undefined, "compare-reference");
    compare.append(checked, "I verified the workspace and member references with the other person through a separate trusted channel. People choose their own names.");
    const confirm = button(incoming ? "Accept ownership" : "Send ownership offer", () => incoming ?
      decide("accept", "You now own this workspace.") :
      decide("offer", "Offer sent. Ask the member to check ownership offers in People."), "primary");
    confirm.disabled = true;
    checked.onchange = () => { confirm.disabled = !checked.checked; };
    panel.append(compare, confirm);
  }
  if (incoming) panel.append(button("Decline offer", () => decide("decline", "Offer declined."), "danger"));
  if (outgoing) panel.append(button("Cancel offer", () => decide("cancel", "Offer cancelled."), "danger"));
}

async function people() {
  const members = await roster();
  const panel = screen("People", node("h2", membership.name), ...profile(members), exportPanel());
  sidebar();
  if (!localMac && membership.role !== "viewer") {
    const section = node("section");
    section.append(node("h3", "Ownership"),
      node("small", "Your member reference · " + members.find(person => person.self).id),
      button(membership.role === "owner" ? "Manage ownership" : "Check ownership offers", () => ownership()));
    panel.append(section);
  }
  if (membership.role !== "owner") return;
  const recipient = () => [field("recipientIssuer", "Identity issuer"), field("recipientID", "Recipient ID")];
  panel.append(node("h3", "Manage access"),
    node("p", "Share this workspace ID privately. A teammate can use it to request an invitation from Workspaces."),
    node("small", "Workspace ID · " + space, "workspace-reference"), usagePanel(),
    form([field("code", "Request code", 43)], "Review request", reviewRequest),
    form([node("h3", "Invite by identity provider"),
      node("small", "Use this option if you already verified the exact provider and recipient IDs."),
      ...recipient(), invitationRole()], "Create invitation", async data => {
      return showInvitation(await post("invites/create", { workspaceID: space, ...data }));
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

// Retain controls and an unfinished creation only inside this workspace.
// Never infer the version to save from a card. Opening it reads fresh details.
let ticketView;

function ticketCard(ticket, people, board) {
  const card = button(undefined, () => readTicket(ticket), "choice ticket-card");
  card.dataset.ticket = ticket.id;
  const origin = channels.find(entry => entry.id === ticket.channelID);
  const reference = node("small", ticket.messageID && origin ?
    "#" + origin.name + " · " + ticket.id.slice(0,8) : ticketReference(ticket));
  if (ticket.messageID) reference.prepend(icon("thread"));
  const priority = node("small", priorities.get(ticket.priority), "priority " + ticket.priority);
  const person = assignee(people, ticket.assigneeID);
  const label = node("span", person, "card-assignee");
  label.prepend(ticket.assigneeID ? avatar(person,ticket.assigneeID) : icon("person"));
  const excerpt = Array.from(ticket.body.slice(0,240));
  card.append(reference, node("strong", excerpt.slice(0,120).join("") + (excerpt.length > 120 ? "…" : "")));
  if (!board) card.append(node("small", statuses.get(ticket.status), "card-status " + ticket.status));
  card.append(priority, label);
  return card;
}

function drawBoard(collection, visible, people, status) {
  for (const [id,name] of statuses) {
    if (status !== "*" && status !== id) continue;
    const tickets = visible.filter(ticket => ticket.status === id);
    const lane = node("section", undefined, "lane " + id);
    lane.dataset.status = id;
    const title = node("h3", name);
    title.append(node("span", String(tickets.length)));
    lane.append(title);
    for (const ticket of tickets) lane.append(ticketCard(ticket, people, true));
    if (!tickets.length) lane.append(node("p", "No tickets", "lane-empty"));
    collection.append(lane);
  }
}

async function ticketSnapshot() {
  const items = (await list("tickets", space)).reverse();
  const people = await assignable();
  for (const { assigneeID } of items) people.set(assigneeID, assignee(people, assigneeID));
  return { items, people };
}

async function tickets(focusID) {
  let { items, people } = await ticketSnapshot();
  const state = ticketView ?? { mode:"List", selections:{}, draft:{} };
  const collection = node("div");
  const filters = node("div", undefined, "ticket-filters");
  filters.append(ticketSelect("status", "Status", statuses, state.selections.status, true),
    ticketSelect("priority", "Priority", priorities, state.selections.priority, true),
    ticketSelect("assigneeID", "Assigned to", people, state.selections.assigneeID, true));
  const controls = [...filters.querySelectorAll("select")];
  const total = node("span");
  total.setAttribute("role", "status");
  const modes = node("div", undefined, "ticket-modes");
  modes.setAttribute("role", "group");
  modes.setAttribute("aria-label", "Ticket view");
  for (const mode of ["List","Board"]) {
    const toggle = button(mode, () => { state.mode = mode; draw(); });
    toggle.prepend(icon(mode.toLowerCase()));
    modes.append(toggle);
  }
  function draw() {
    const board = state.mode === "Board";
    for (const toggle of modes.children) toggle.setAttribute("aria-pressed", String(toggle.textContent === state.mode));
    state.selections = Object.fromEntries(controls.map(s => [s.name,s.value]));
    const visible = items.filter(t => controls.every(s => s.value === "*" || t[s.name] === s.value));
    total.textContent = visible.length + " of " + items.length + " tickets";
    collection.className = board ? "ticket-board" : "ticket-list";
    collection.replaceChildren();
    if (!visible.length) collection.append(node("p", items.length ? "No matching tickets." : "No tickets yet."));
    else if (board) drawBoard(collection, visible, people, state.selections.status);
    else for (const ticket of visible) collection.append(ticketCard(ticket,people,false));
  }
  function focusCard(id) {
    const card = [...collection.querySelectorAll("button")].find(item => item.dataset.ticket === id);
    (card || controls[0]).focus();
    card?.scrollIntoView({ block:"nearest" });
  }
  filters.onchange = draw;
  const summary = node("div", undefined, "filter-summary");
  summary.append(total, button("Clear filters", () => {
    for (const control of controls) control.value = "*";
    draw();
    controls[0].focus();
  }));
  const toolbar = node("div", undefined, "ticket-toolbar");
  toolbar.append(modes);
  const panel = screen("Tickets", toolbar, filters, summary, collection);
  panel.classList.add("ticket-index");
  if (membership.role !== "viewer") {
    const editor = form([node("h3", "Create a ticket"), field("ticketID", "Unique ticket ID", 120, state.draft.ticketID),
      field("body", "Ticket text", 32768, state.draft.body)], "Create ticket", async data => {
      await post("tickets/create", { workspaceID: space, ...data });
      state.draft = {};
      editor.reset();
      await readTicket({ id: data.ticketID });
    });
    const hide = button("Hide form", () => {
      editor.hidden = true;
      if (state.draft.ticketID || state.draft.body) create.textContent = "Resume draft";
      create.setAttribute("aria-expanded","false");
      create.focus();
    });
    editor.append(hide);
    editor.oninput = () => { state.draft = Object.fromEntries(new FormData(editor)); };
    const create = button("New ticket", () => {
      create.textContent = "New ticket";
      editor.hidden = false;
      create.setAttribute("aria-expanded","true");
      editor.elements.ticketID.focus();
    }, "primary");
    editor.id = "create-ticket";
    editor.hidden = !(state.draft.ticketID || state.draft.body);
    create.setAttribute("aria-controls",editor.id);
    create.setAttribute("aria-expanded",String(!editor.hidden));
    toolbar.append(create);
    panel.append(editor);
  }
  state.panel = panel;
  state.update = async () => {
    const next = await ticketSnapshot();
    if (!panel.isConnected) return;
    const namesChanged = people.size !== next.people.size || [...people].some(([id,name]) => next.people.get(id) !== name);
    if (!namesChanged && items.length === next.items.length &&
        items.every((item,i) => item.id === next.items[i].id && item.version === next.items[i].version)) return;
    const focused = collection.contains(document.activeElement) ? document.activeElement.dataset.ticket : null;
    items = next.items;
    people = next.people;
    if (namesChanged) {
      const picker = controls.find(s => s.name === "assigneeID");
      const selected = picker.value;
      picker.replaceChildren(new Option("All","*"));
      for (const [id,label] of people) picker.add(new Option(label,id));
      if (people.has(selected)) picker.value = selected;
    }
    draw();
    if (focused) focusCard(focused);
  };
  ticketView = state;
  draw();
  $("search").hidden = false;
  $("refresh").hidden = false;
  sidebar();
  if (focusID) focusCard(focusID);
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
  const existing = async () => (await channelLinks(origin.id)).get(msg.id);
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

async function checklistHistory(target, current) {
  const section = node("section", undefined, "checklist-history");
  const earlier = button("Show earlier checklists", load);
  const entries = node("div");
  let before = "";
  section.append(node("h3", "Saved checklists"), entries, earlier);
  async function load() {
    const page = await post("tickets/checklists", { ...target, before });
    if (page.version !== current.version) {
      section.replaceChildren(node("p", "The ticket changed. Reload it to see the latest checklists."));
      return;
    }
    if (!page.entries.length) {
      if (!before) return null;
      earlier.remove();
      entries.lastElementChild.querySelector("summary").focus();
      notice("No earlier checklists.");
      return section;
    }
    const labels = memberLabels(await roster());
    const first = entries.children.length;
    for (const entry of page.entries) {
      const detail = node("details");
      const label = entry.version === current.version ? "Current version" : "Earlier version";
      const time = new Date(entry.at).toLocaleString();
      const actor = labels.get(entry.memberID) ?? "Former member";
      const summary = node("summary", label + " · " + time);
      detail.append(summary,
        node("small", "Saved by a workspace owner · " + actor),
        node("small", "Ticket version " + entry.version),
        node("div", entry.result, "text"));
      entries.append(detail);
      before = entry.id;
    }
    earlier.hidden = page.entries.length < 5;
    if (first) entries.children[first].querySelector("summary").focus();
    return section;
  }
  const result = await load();
  return result === null ? null : section;
}

async function readTicket(ticket) {
  const target = { workspaceID: space, ticketID: ticket.id };
  const current = await post("tickets/read", target);
  const source = ticket.messageID ? await post("tickets/source", target) : null;
  const people = await assignable();
  const activity = await activityPanel(target, current, people);
  const checklists = await checklistHistory(target, current);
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
  $("search").hidden = false;
  if (checklists) panel.append(checklists);
  panel.append(activity, reload, button("All tickets", () => tickets(ticket.id)));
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
    node("p", "Only the two of you can open this chat. Messages are saved on the server. Verify unfamiliar names before sending."));
  panel.classList.add("direct-panel");
  direct = { panel };
  sidebar();
  $("search").hidden = false;
  $("refresh").hidden = false;
  await refreshDirect(direct);
}

async function openDirect(memberID, existing) {
  const entry = existing || await post("direct/open", { workspaceID: space, memberID });
  if (entry.memberID !== memberID || !entry.id) throw 403;
  screen("Direct messages");
  direct = { id: entry.id, memberID, rows: [] };
  sidebar();
  $("search").hidden = false;
  $("refresh").hidden = false;
  await refreshDirect(direct);
  if (direct?.writable) $("composer").elements.body.focus();
}

function verification(members, labels, peer) {
  const details = node("details", undefined, "verify-peer");
  details.append(node("summary", peer ? "Verify recipient" : "Verify member references"),
    node("p", "Names are unverified. Compare these references with your teammate in a trusted place before sending."));
  for (const member of members.filter(m => m.self || !peer || m.id === peer.id)) {
    const row = node("div");
    row.append(node("bdi", member.self ? "Your member reference" : labels.get(member.id)), node("code", member.id));
    details.append(row);
  }
  return details;
}

function drawDirectList(chat, members, conversations, labels) {
  const peers = members.filter(m => !m.self);
  const items = node("section", undefined, "direct-choices");
  chat.current = new Map(conversations.map(c => [c.memberID, c]));
  const current = document.activeElement.dataset.peer;
  const references = verification(members, labels);
  references.open = !!chat.panel.querySelector(".verify-peer[open]");
  items.append(references);
  for (const resume of [true, false]) {
    const choices = peers.filter(member => resume ? chat.current.has(member.id) :
      !chat.current.has(member.id) && member.role !== "viewer" && membership.role !== "viewer");
    if (!choices.length) continue;
    items.append(node("h3", resume ? "Conversations" : "Start a conversation"));
    for (const peer of choices) {
      const open = button(undefined, () => openDirect(peer.id, chat.current.get(peer.id)), "choice");
      open.dataset.peer = peer.id;
      const name = labels.get(peer.id);
      open.append(avatar(name, peer.id), node("strong", name), node("span", peer.role), icon("arrow"));
      items.append(open);
    }
  }
  if (!items.querySelector("button")) items.append(node("p", membership.role === "viewer" ?
    "No conversations to read. Viewers cannot start or send direct messages." : "No teammates available. A member or owner can join you here."));
  const previous = chat.panel.querySelector(".direct-choices");
  if (previous?.isEqualNode(items)) return;
  const checking = previous?.querySelector("summary") === document.activeElement;
  if (previous) previous.replaceWith(items);
  else chat.panel.append(items);
  if (checking) references.querySelector("summary").focus({ preventScroll:true });
  if (current) {
    const next = [...items.querySelectorAll("button")].find(el => el.dataset.peer === current);
    (next || $("title")).focus({preventScroll:true});
  }
}

function recipientControls(chat, peer, members, labels, conversations) {
  const recipient = $("recipient");
  const picker = node("select");
  picker.setAttribute("aria-label", "Switch conversation");
  for (const conversation of conversations) {
    const label = labels.get(conversation.memberID);
    if (!label) continue;
    // Keep similar long names distinguishable even when a phone clips the end.
    const choice = label.length > 24 ? conversation.memberID.slice(0,8) + " · " + label : label;
    picker.add(new Option(choice, conversation.id));
  }
  picker.add(new Option("Choose another teammate…", ""));
  picker.value = chat.id;
  picker.onchange = () => {
    const next = conversations.find(c => c.id === picker.value);
    picker.value = chat.id;
    action(() => next ? openDirect(next.memberID, next) : directList());
  };
  const references = verification(members, labels, peer);
  references.open = !!recipient.querySelector("details[open]");
  const key = JSON.stringify([conversations, Array.from(picker.options, option => option.label)]);
  if (key === chat.selector) return;
  chat.selector = key;
  const focused = recipient.contains(document.activeElement) && document.activeElement.tagName;
  recipient.replaceChildren(avatar(labels.get(peer.id), peer.id), picker, references);
  if (focused) recipient.querySelector(focused)?.focus({preventScroll:true});
}

function messageRow(msg, author, reply = false) {
  const article = node("article", undefined, reply ? "reply" : "message");
  const date = new Date(msg.createdAt);
  const time = node("time", date.toLocaleString(undefined, {month:"short",day:"numeric",hour:"numeric",minute:"2-digit"}));
  time.dateTime = msg.createdAt;
  time.title = date.toLocaleString();
  article.append(avatar(author, msg.authorID), node("strong", author), time, node("p", msg.body));
  return article;
}

function drawDirectChat(chat, peer, members, labels, conversations, changed) {
  // The picker keeps the full disambiguated label. Only these two people
  // can speak here. Never shorten a name that could impersonate the sender.
  const name = peer.name && !/^you(?:$|\s)/i.test(peer.name.normalize("NFKC")) ? peer.name : labels.get(peer.id);
  const canWrite = membership.role !== "viewer" && peer.role !== "viewer";
  if (!$("messages")) {
    const recipient = node("div", undefined, "recipient");
    recipient.id = "recipient";
    const history = node("div");
    history.id = "messages";
    history.tabIndex = 0;
    history.setAttribute("role", "region");
    history.setAttribute("aria-label", "Direct messages");
    view.className = "chat";
    view.replaceChildren(recipient, history);
  }
  recipientControls(chat, peer, members, labels, conversations);
  const history = $("messages");
  if (changed || chat.name !== name) {
    const bottom = history.scrollHeight - history.scrollTop - history.clientHeight < 6;
    const top = history.scrollTop;
    history.replaceChildren(...chat.rows.map(msg => messageRow(msg, msg.authorID === peer.id ? name : "You")));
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
  styleComposer(submit);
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
  drawDirectChat(chat, peer, members, labels, visible, received.length > 0);
}

async function channelLinks(channelID) {
  const links = await list("tickets", space, channelID);
  return new Map(links.map(link => [link.messageID, link]));
}

async function channelReactions(channelID) {
  const groups = await list("reactions", space, channelID);
  return new Map(groups.map(group => [group.id, group]));
}

function drawReactions(article, messageID) {
  const group = channel.reactions.get(messageID);
  const writable = membership.role !== "viewer";
  if (!group && !writable) return;
  const bar = node("div", undefined, "reactions");
  bar.setAttribute("role", "group");
  bar.setAttribute("aria-label", "Reactions");
  const attribution = document.createDocumentFragment();
  for (const [reaction, emoji, label] of [["like","👍","Like"], ["celebrate","🎉","Celebrate"], ["eyes","👀","Looking"]]) {
    const ids = group?.[reaction] || [];
    const mine = ids.includes(channel.self);
    const id = reaction + "-" + messageID;
    if (writable) {
      const toggle = button(emoji + " " + ids.length, async () => {
        await post("reactions/set", {workspaceID:space, channelID:channel.id, messageID, reaction, active:String(!mine)});
        await refresh();
      });
      toggle.id = id;
      toggle.title = label;
      toggle.setAttribute("aria-label", label + ", " + ids.length);
      toggle.setAttribute("aria-pressed", String(mine));
      if (ids.length) toggle.setAttribute("aria-describedby", id + "-names");
      bar.append(toggle);
    }
    if (!ids.length) continue;
    const names = node("div", label + " (" + ids.length + ") · ", "attribution");
    names.id = reaction + "-" + messageID + "-names";
    ids.forEach((id, i) => {
      if (i) names.append(", ");
      names.append(node("bdi", authors.get(id) || "Former member"));
    });
    attribution.append(names);
  }
  bar.append(attribution);
  article.append(bar);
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
    const article = messageRow(msg, authors.get(msg.authorID) || "Former member", Boolean(msg.parentID));
    article.id = "message-" + msg.id;
    article.tabIndex = -1;
    if (msg.mentionIDs) {
      const recipients = node("div", undefined, "mention-chips");
      for (const id of msg.mentionIDs.split(",")) {
        recipients.append(node("bdi", "@" + (authors.get(id) || "Former member"), "mention"));
      }
      article.append(recipients);
    }
    drawReactions(article, msg.id);
    const ticket = channel.links.get(msg.id);
    if (ticket) {
      const open = button(undefined, () => readTicket(ticket), "linked-ticket");
      open.id = "make-" + msg.id;
      open.append(icon("ticket"), node("span", "Open ticket · " + statuses.get(ticket.status)),
        node("bdi", ticket.excerpt));
      article.append(open);
    } else if (membership.role !== "viewer") {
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

function styleComposer(submit) {
  submit.id = "composer";
  const input = submit.elements.body;
  const caption = input.parentElement.firstChild;
  input.placeholder = caption.textContent;
  input.setAttribute("aria-label", caption.textContent);
  caption.remove();
  const send = submit.querySelector(".primary");
  send.title = send.textContent + " (Enter)";
  send.setAttribute("aria-label", send.textContent);
  send.replaceChildren(icon("send"));
}

async function mentions() {
  const panel = screen("Mentions", node("h2", "Mentions in " + membership.name),
    node("p", "Channel posts and replies where someone selected you."), button("Refresh mentions", mentions));
  sidebar();
  const results = node("div", undefined, "mention-results");
  const more = button("Show earlier mentions", load);
  more.hidden = true;
  panel.append(results, more);
  let after = "";
  async function load() {
    const {messages: rows} = await post("messages/list", {workspaceID:space, scope:"mentions", after, limit:"25"});
    const entries = await list("channels",space);
    const labels = memberLabels(await roster());
    channels = entries;
    const first = results.children.length;
    for (const row of rows) {
      const entry = entries.find(item => item.id === row.channelID);
      if (!entry) throw 403;
      const open = button(undefined, () => openChannel(entry,row.id), "mention-result");
      open.append(node("strong", "#" + entry.name + (row.parentID ? " · Reply" : " · Message")),
        node("span", row.body), node("small", (labels.get(row.authorID) || "Former member") + " · " + new Date(row.createdAt).toLocaleString()));
      results.append(open);
      after = row.channelID + "/" + row.id;
    }
    if (!results.children.length) results.append(node("p", "No mentions yet."));
    more.hidden = rows.length < 25;
    if (first) (results.children[first] || results.lastElementChild).focus();
  }
  await load();
}

function pickMention(input, selected, update, trigger) {
  const dialog = node("dialog", undefined, "finder");
  dialog.setAttribute("aria-label","Mention a member");
  const search = node("input");
  search.autocomplete = "off";
  search.setAttribute("role","combobox");
  search.setAttribute("aria-label","Find a member");
  search.setAttribute("aria-autocomplete","list");
  search.setAttribute("aria-expanded","true");
  search.setAttribute("aria-controls","mention-options");
  search.placeholder = "Find a member";
  const options = node("div");
  options.id = "mention-options";
  options.setAttribute("role","listbox");
  options.setAttribute("aria-label","Members");
  const hint = node("p");
  hint.setAttribute("role","status");
  let index;
  function choose(id) {
    selected.add(id);
    if (trigger !== undefined) input.setRangeText("", trigger, trigger + 1, "end");
    update();
    dialog.close();
  }
  function filter() {
    options.replaceChildren();
    index = -1;
    search.removeAttribute("aria-activedescendant");
    for (const [id,label] of authors) {
      if (id === channel.self || selected.has(id) || !label.toLowerCase().includes(search.value.trim().toLowerCase())) continue;
      const item = node("div",label);
      item.setAttribute("role","option");
      item.id = "mention-" + id;
      item.onclick = () => choose(id);
      options.append(item);
    }
    hint.textContent = options.children.length ? "Use the arrow keys and Enter to select. Escape cancels." : "No matching teammates.";
  }
  search.oninput = filter;
  search.onkeydown = event => {
    if (event.isComposing) return;
    const items = options.children;
    if (event.key === "Enter") {
      event.preventDefault();
      items[index]?.click();
    } else if (items.length && ["ArrowDown","ArrowUp"].includes(event.key)) {
      event.preventDefault();
      items[index]?.removeAttribute("aria-selected");
      index = event.key === "ArrowDown" ? (index+1)%items.length : (index<=0 ? items.length-1 : index-1);
      items[index].setAttribute("aria-selected","true");
      search.setAttribute("aria-activedescendant",items[index].id);
      items[index].scrollIntoView({block:"nearest"});
    }
  };
  dialog.append(node("h2","Mention a member"),search,hint,options,button("Cancel",()=>dialog.close()));
  dialog.onclose = () => { dialog.remove(); if(input.isConnected) input.focus(); };
  view.append(dialog);
  filter();
  dialog.showModal();
  search.focus();
}

function composer(parent) {
  const label = parent ? "Reply in thread" : "Message #" + channel.name;
  const old = $("composer");
  const key = channel.id + "/" + (parent?.id || "");
  const draft = drafts.get(key);
  const selected = new Set(draft?.ids);
  const submit = form([field("body", label, 16000, draft?.body)], parent ? "Send reply" : "Send", async data => {
    if (selected.size) data.mentionIDs = [...selected].join(",");
    await post("messages/create", { workspaceID: space, channelID: channel.id, parentID: parent?.id || "", ...data });
    drafts.delete(key);
    composer();
    await refresh();
    $("composer")?.elements.body.focus();
  });
  styleComposer(submit);
  const input = submit.elements.body;
  const chips = node("div", undefined, "mention-chips");
  const add = button("@", () => pickMention(input, selected, update));
  add.setAttribute("aria-label","Mention a member");
  add.title = "Mention a member";
  submit.insertBefore(add, submit.querySelector(".primary"));
  submit.prepend(chips);
  submit.classList.add("channel-composer");
  function update() {
    saveDraft();
    chips.replaceChildren();
    for (const id of selected) {
      const label = authors.get(id) || "Former member";
      const remove = button("@" + label + " ×", () => { selected.delete(id); update(); input.focus(); });
      remove.setAttribute("aria-label","Remove mention of " + label);
      chips.append(remove);
    }
    chips.hidden = !selected.size;
    add.disabled = selected.size >= 10;
  }
  function saveDraft() {
    if (input.value || selected.size) drafts.set(key, {body:input.value, ids:[...selected]});
    else drafts.delete(key);
  }
  channel.updateMentions = update;
  update();
  input.oninput = event => {
    saveDraft();
    const end = input.selectionStart;
    if (!event.isComposing && !add.disabled && event.data === "@" && /(^|\s)@$/.test(input.value.slice(0,end))) {
      pickMention(input, selected, update, end-1);
    }
  };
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
  const links = await channelLinks(entry.id);
  const reactions = await channelReactions(entry.id);
  const members = await roster();
  authors = memberLabels(members);
  screen("# " + entry.name);
  $("search").hidden = false;
  $("refresh").hidden = false;
  channel = { ...entry, links, reactions, self: members.find(member => member.self).id };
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
    target.focus();
    target.scrollIntoView({ block: "center" });
  }
}

// Search uses only the existing authorized team pages. Text stays local,
// never in a URL, request, saved form field, log or direct-message lookup.
async function* sharedRows(workspaceID, signal) {
  async function* pages(kind, channelID) {
    let after = "";
    for (;;) {
      const query = {workspaceID, after, limit:"25"};
      if (channelID) query.channelID = channelID;
      const rows = (await post(kind + "/list", query, signal))[kind];
      yield rows;
      if (rows.length < 25) return;
      after = rows.at(-1).id;
    }
  }
  for await (const page of pages("tickets")) {
    for (const ticket of page) yield {ticket};
    yield null; // A page boundary also counts when there are no matches.
  }
  for await (const entries of pages("channels")) {
    yield null;
    for (const entry of entries) {
      for await (const rows of pages("messages", entry.id)) {
        for (const message of rows) yield {entry, message};
        yield null;
      }
    }
  }
}

function searchHit({ticket, entry, message}, query) {
  const body = (ticket ?? message).body;
  const match = query.exec(body);
  const idMatch = ticket && query.exec(ticket.id);
  if (!match && !idMatch) return;
  const label = ticket ? "Ticket · " + (ticket.messageID && !idMatch ? ticket.id.slice(0,8) : ticket.id) :
    (message.parentID ? "Reply" : "Message") + " · #" + entry.name;
  const hit = button(undefined, async () => {
    closeSearch();
    if (ticket) await readTicket(ticket);
    else {
      if (!channels.some(c => c.id === entry.id)) channels = await list("channels", space);
      await openChannel(entry, message.id);
    }
  }, "search-hit");
  const start = Math.max(0, (match?.index ?? 0) - 55);
  const end = start + Math.max(155, (match?.[0].length ?? 0) + 75);
  const excerpt = node("span");
  if (start) excerpt.append("…");
  if (match) {
    excerpt.append(body.slice(start, match.index), node("mark",match[0]),
      body.slice(match.index + match[0].length,end));
  } else excerpt.append(body.slice(start,end));
  if (end < body.length) excerpt.append("…");
  const context = node("strong", label);
  context.prepend(icon(ticket ? "ticket" : "thread"));
  hit.append(context, excerpt);
  return hit;
}

let finder;
function closeSearch() {
  if (!finder) return;
  finder.cancel();
  finder.dialog.close();
  finder.dialog.remove();
  finder = undefined;
}

function searchWorkspace() {
  if (finder || busy || !space || $("search").hidden) return;
  const workspace = space;
  const dialog = node("dialog", undefined, "finder");
  const title = node("h2", "Search " + membership.name);
  title.id = "search-title";
  dialog.setAttribute("aria-labelledby",title.id);
  const heading = node("div", undefined, "finder-heading");
  heading.append(title, button("Close",closeSearch));
  const scope = node("p", "Shared ticket IDs and text, channel messages and replies. Direct messages are excluded.");
  scope.id = "search-scope";
  const tools = node("div", undefined, "finder-tools");
  const input = node("input");
  input.type = "search";
  input.maxLength = 160;
  input.setAttribute("autocorrect","off");
  input.autocomplete = "off";
  input.spellcheck = false;
  input.setAttribute("aria-label","Search text");
  input.setAttribute("aria-describedby",scope.id);
  input.placeholder = "Find a ticket or message";
  const submit = node("button","Search","primary");
  const stop = node("button","Stop search");
  const more = node("button","Continue search");
  const summary = node("p");
  summary.setAttribute("role","status");
  const hits = node("div", undefined, "search-results");
  tools.append(input, submit, stop);
  dialog.append(heading,scope,tools,summary,hits,more);
  let controller, rows, query, count;
  function cancel() {
    controller?.abort();
    rows = controller = undefined;
    hits.replaceChildren();
    summary.textContent = "";
    more.hidden = stop.hidden = true;
    submit.hidden = false;
    submit.disabled = !input.value.trim();
  }
  async function run(continuing) {
    if (!continuing) {
      cancel();
      const text = input.value.trim();
      if (!text) return;
      // Match literal text, preserving the original offsets for highlighting.
      query = new RegExp(text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "iu");
      count = 0;
      controller = new AbortController();
      rows = sharedRows(workspace, controller.signal);
    }
    const {signal} = controller;
    hits.replaceChildren();
    more.hidden = submit.hidden = true;
    stop.hidden = false;
    summary.textContent = "Searching shared work…";
    if (continuing) stop.focus();
    try {
      const batch = [];
      let complete = false;
      let pages = 0;
      while (pages < 8 && batch.length < 20) {
        const {done,value} = await rows.next();
        if (signal.aborted) return;
        if (done) { complete = true; break; }
        if (!value) { pages++; continue; }
        const hit = searchHit(value,query);
        if (hit) batch.push(hit);
      }
      // A successful earlier page is insufficient if access changed in flight.
      await post("channels/list", {workspaceID:workspace,after:"",limit:"1"}, signal);
      if (signal.aborted) return;
      const first = count + 1;
      count += batch.length;
      hits.append(...batch);
      summary.textContent = complete && !count ? "No matches in shared work." :
        (complete ? "Search complete. " : "Partial results. ") +
        (batch.length ? "Showing " + (batch.length === 1 ? "match " + count :
          "matches " + first + "–" + count) + "." : "No matches in this batch.") +
        (complete ? "" : " Continue to check more.");
      more.hidden = complete;
      stop.hidden = true;
      submit.hidden = false;
      if (continuing) (hits.firstChild || (complete ? input : more)).focus();
      hits.scrollTop = 0;
    } catch {
      if (signal.aborted) return;
      cancel();
      summary.textContent = "Unable to verify results. Please try again.";
      await access(generation);
    }
  }
  input.oninput = cancel;
  input.onkeydown = event => {
    if (event.key === "Enter" && !event.isComposing && stop.hidden) {
      event.preventDefault();
      run(false);
    }
  };
  submit.onclick = () => run(false);
  more.onclick = () => run(true);
  stop.onclick = () => {
    cancel();
    summary.textContent = "Search stopped.";
    input.focus();
  };
  dialog.oncancel = event => { event.preventDefault(); closeSearch(); };
  cancel();
  finder = {dialog,cancel};
  if (direct) dialog.classList.add("cover-private");
  document.body.append(dialog);
  dialog.showModal();
  input.focus();
}

$("search").append(icon("search"),node("span","Search"));
$("search").onclick = searchWorkspace;
document.addEventListener("keydown", event => {
  if ($("mention-options") || event.isComposing || event.altKey || event.shiftKey || !(event.metaKey || event.ctrlKey) ||
      event.key.toLowerCase() !== "k" || $("search").hidden) return;
  event.preventDefault();
  searchWorkspace();
});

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
    if (ticketView?.panel.isConnected) await ticketView.update();
    const received = channel ? await list("messages", space, channel.id, messages.at(-1)?.id) : [];
    // Older posts can acquire a ticket or a new status without a new message.
    // Recheck membership after the link pages and before rendering them.
    const links = channel ? await channelLinks(channel.id) : null;
    const reactions = channel ? await channelReactions(channel.id) : null;
    const active = channel || $("roster") ? await roster() : null;
    if (stamp !== generation) return;
    if (active && $("roster")) drawMembers($("roster"), active);
    let renamed = false;
    if (active && channel) {
      const updated = memberLabels(active);
      renamed = updated.size !== authors.size || [...updated].some(([id, label]) => authors.get(id) !== label);
      authors = updated;
      if (renamed) channel.updateMentions?.();
    }
    if (added.length) { channels.push(...added); sidebar(); }
    const changed = links && (links.size !== channel.links.size || Array.from(links.values()).some(link => {
      const old = channel.links.get(link.messageID);
      return old?.id !== link.id || old.status !== link.status || old.excerpt !== link.excerpt;
    }));
    if (changed) channel.links = links;
    const reacted = reactions && (reactions.size !== channel.reactions.size ||
      [...reactions].some(([id, group]) => JSON.stringify(group) !== JSON.stringify(channel.reactions.get(id))));
    if (reacted) channel.reactions = reactions;
    if (received.length || renamed || changed || reacted) { messages.push(...received); drawMessages(); }
  } catch {
    if (stamp === generation && direct) closeDirect();
    if (await access(stamp)) notice("Could not refresh the workspace. Try again.", true);
  }
}

$("refresh").setAttribute("aria-label", "Refresh");
$("refresh").title = "Refresh";
$("refresh").replaceChildren(icon("refresh"));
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
  if (busy || updating || (!space && !choices && !$("closure")) || document.hidden) return;
  updating = true;
  const stamp = generation;
  try {
    if (finder && !direct) await access(stamp);
    else if ($("closure")) await directory();
    else if (choices) showChoices(choices, await directory());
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
document.addEventListener("visibilitychange", () => {
  if (document.hidden) closeSearch();
  else sync();
});
changes.onmessage = () => {
  signedOut();
  notice("Another tab changed the session. Check the current session or sign in.");
};
window.addEventListener("pagehide", signedOut);
window.addEventListener("pageshow", event => {
  if (event.persisted) action(() => checkSession(undefined, true));
});
action(() => checkSession(undefined, true));
