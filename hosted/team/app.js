import identify from "./identity.js";

const $ = id => document.getElementById(id);
const drafts = new Map();
const view = $("view");
let csrf, space, channel, channels, messages, busy = false, generation = 0;

// The server remains the authority on every operation. Never use names,
// invitation references or ticket IDs as grants.
async function post(path, data = {}) {
  const start = generation;
  const headers = { "Content-Type": "application/json" };
  if (csrf) headers["X-Workngn-CSRF"] = csrf;
  const res = await fetch("/api/" + path, {
    method: "POST", headers, body: JSON.stringify(data), credentials: "same-origin",
    mode: "same-origin", cache: "no-store", redirect: "error", signal: AbortSignal.timeout(16000),
  });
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
  busy = true;
  const stamp = ++generation;
  notice();
  try {
    await fn();
  } catch (err) {
    if (stamp !== generation) return;
    if (err === 403 && space && !await access(stamp)) return;
    notice(err === 403 ? "Access denied. Check your session, role and references." :
      err === 400 ? "Check the fields and try again." :
        "Could not confirm the result. Check the workspace before trying again.", true);
  } finally {
    busy = false;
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
  drafts.clear();
  space = channel = null;
  channels = [];
  messages = [];
  $("refresh").hidden = true;
  $("nav").replaceChildren();
  view.replaceChildren();
  notice();
}

function signedOut() {
  generation++;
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
    csrf = result.csrf;
    choose();
  }, "primary");
  enter.disabled = !identify;
  screen("Shared workspace", node("h2", "Work together in one place"),
    node("p", "Use your team’s verified identity to open channels, reply to teammates and review tickets."),
    enter, node("small", identify ? "Reloading requires a fresh sign-in." : "Your operator needs to configure sign-in."));
}

function choose() {
  clear();
  $("logout").hidden = false;
  const reference = () => field("workspaceID", "Workspace ID");
  screen("Workspaces", node("h2", "Open a shared workspace"),
    form([reference()], "Open workspace", ({ workspaceID }) => enterSpace(workspaceID)),
    form([node("h3", "Have an invitation?"), reference(), field("inviteID", "Invitation ID")],
      "Review invitation", async data => {
        const invite = await post("invites/read", data);
        screen("Invitation", node("h2", invite.name), node("p", "Your role will be " + invite.role + "."),
          node("small", "Workspace ID · " + data.workspaceID),
          button("Accept invitation", async () => {
            await post("invites/accept", data);
            await enterSpace(data.workspaceID);
          }, "primary"), button("Back", choose));
      }),
    form([node("h3", "Start a team"), field("name", "New workspace name", 120)],
      "Create workspace", async data => {
        const result = await post("workspaces/create", data);
        await enterSpace(result.workspaceID);
      }));
}

async function list(kind, workspaceID, channelID, after = "") {
  const items = [];
  for (;;) {
    const query = { workspaceID, after, limit: "100" };
    if (channelID) query.channelID = channelID;
    const page = (await post(kind + "/list", query))[kind];
    items.push(...page);
    if (page.length < 100) return items;
    after = page.at(-1).id;
  }
}

async function enterSpace(id) {
  const result = await list("channels", id);
  clear();
  space = id;
  channels = result;
  sidebar();
  if (channels.length) await openChannel(channels[0]);
  else newChannel();
}

function sidebar() {
  const nav = $("nav");
  nav.replaceChildren(button("Workspaces", choose), button("Tickets", tickets), button("People", people),
    node("strong", "Channels"), button("+ New channel", newChannel));
  for (const entry of channels) {
    const open = button("# " + entry.name, () => openChannel(entry));
    if (channel?.id === entry.id) open.setAttribute("aria-current", "page");
    nav.append(open);
  }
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

function people() {
  const recipient = () => [field("recipientIssuer", "Identity issuer"), field("recipientID", "Recipient ID")];
  const role = node("label", "Access");
  const select = node("select");
  select.name = "role";
  select.add(new Option("Viewer · Read", "viewer"));
  select.add(new Option("Member · Read and contribute", "member"));
  role.append(select);
  const panel = screen("People", node("h2", "Manage access"),
    node("p", "Only owners can invite or remove people. Verify the recipient’s identity with your provider first."),
    node("small", "Workspace ID · " + space),
    form([...recipient(), role], "Create invitation", async data => {
      const invitation = await post("invites/create", { workspaceID: space, ...data });
      screen("Invitation created", node("h2", "Send both IDs privately"),
        node("p", "Only the intended recipient can use this invitation. It expires in seven days."),
        node("strong", "Workspace ID"), node("code", space), node("strong", "Invitation ID"), node("code", invitation.inviteID),
        button("Revoke invitation", async () => {
          await post("invites/revoke", { workspaceID: space, inviteID: invitation.inviteID });
          people();
          notice("Invitation revoked.");
        }, "danger"), button("Back to people", people));
    }));
  panel.append(form([node("h3", "Remove a member"), ...recipient()], "Review removal", data => {
    screen("Remove access", node("h2", "Remove this person?"),
      node("p", data.recipientIssuer + " · " + data.recipientID),
      node("p", "They will lose access to this workspace. Any copies they already have remain with them."),
      button("Remove member", async () => {
        await post("members/remove", { workspaceID: space, ...data });
        people();
        notice("Member removed.");
      }, "danger"), button("Cancel", people));
  }));
  sidebar();
}

function tickets() {
  const id = () => field("ticketID", "Ticket ID", 120);
  screen("Tickets", node("h2", "Review a ticket"),
    form([id()], "Open ticket", data => readTicket(data.ticketID)),
    form([node("h3", "Create a ticket"), node("p", "Choose a unique ID and share it with your team."),
      id(), field("body", "Ticket text", 32768)], "Create ticket", async data => {
      await post("tickets/create", { workspaceID: space, ...data });
      await readTicket(data.ticketID);
    }));
  sidebar();
}

async function readTicket(ticketID) {
  const target = { workspaceID: space, ticketID };
  const current = await post("tickets/read", target);
  screen("Ticket", node("h2", ticketID), node("div", current.body, "text"), button("Edit ticket", () => {
    screen("Edit ticket", node("h2", ticketID),
      form([field("body", "Ticket text", 32768, current.body)], "Save changes", async data => {
        if ((await post("tickets/read", target)).body !== current.body) {
          notice("This ticket changed. Copy your edits and reopen it before saving.", true);
          return;
        }
        await post("tickets/edit", { ...target, ...data });
        await readTicket(ticketID);
      }), button("Cancel", () => readTicket(ticketID)));
  }), button("Reload ticket", () => readTicket(ticketID)));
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
    article.append(node("strong", "Member " + msg.authorID.slice(0, 8)),
      node("small", " · " + new Date(msg.createdAt).toLocaleString()), node("p", msg.body));
    return article;
  }
  const roots = replies.get("") || [];
  history.replaceChildren(...roots.map(msg => {
    const article = line(msg);
    const replyButton = button("Reply", () => composer(msg));
    replyButton.id = "reply-" + msg.id;
    article.append(replyButton);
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
    $("composer").elements.body.focus();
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

async function openChannel(entry) {
  const result = await list("messages", space, entry.id);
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
  composer();
  sidebar();
  drawMessages();
}

async function access(stamp) {
  if (stamp !== generation) return false;
  try {
    await post("channels/list", { workspaceID: space, after: "", limit: "1" });
    return stamp === generation;
  } catch {
    if (stamp === generation) {
      choose();
      notice("Workspace access could not be verified. Open a workspace you can access or sign in again.", true);
    }
    return false;
  }
}

async function refresh() {
  if (!space) return;
  const stamp = generation;
  try {
    const added = await list("channels", space, undefined, channels.at(-1)?.id);
    const received = channel ? await list("messages", space, channel.id, messages.at(-1)?.id) : [];
    if (stamp !== generation) return;
    if (added.length) { channels.push(...added); sidebar(); }
    if (received.length) { messages.push(...received); drawMessages(); }
  } catch {
    if (await access(stamp)) notice("Could not refresh the workspace. Try again.", true);
  }
}

$("refresh").onclick = () => action(refresh);
$("logout").onclick = () => action(async () => {
  try { await post("sign-out"); }
  catch {
    signedOut();
    notice("Cleared this view. Could not confirm sign-out on the server.", true);
    return;
  }
  signedOut();
});
let updating = false;
async function sync() {
  if (busy || updating || !space || document.hidden) return;
  updating = true;
  try { await refresh(); }
  finally { updating = false; }
}
setInterval(sync, 4000);
document.addEventListener("visibilitychange", sync);
window.addEventListener("pagehide", signedOut);
signedOut();
