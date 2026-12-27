const $ = id => document.getElementById(id);
const workspace = $("workspace");
const list = $("list");
let csrf, busy = false;

function node(tag, text) {
  const el = document.createElement(tag);
  el.textContent = text;
  return el;
}

async function post(path, data = {}) {
  const headers = {"Content-Type":"application/json"};
  if (path === "session/resume") headers["X-Workngn-Resume"] = "1";
  else headers["X-Workngn-CSRF"] = csrf;
  const response = await fetch("/api/" + path, {
    method:"POST", mode:"same-origin", redirect:"error", headers, body:JSON.stringify(data)
  });
  if (response.status === 409) throw Error("changed");
  if (!response.ok) throw Error();
  return response.json();
}

function reset() {
  csrf = undefined;
  list.replaceChildren();
  workspace.replaceChildren();
  $("chooser").hidden = true;
  $("scope").textContent = "";
  $("notice").textContent = "Sign in as a workspace owner in this browser, then reload this page.";
}

async function action(task) {
  if (busy) return;
  busy = true;
  const previous = document.activeElement;
  $("chooser").inert = list.inert = true;
  try { await task(); }
  catch (error) {
    if (error.message === "changed" && csrf) {
      list.replaceChildren();
      $("notice").textContent = "The ticket changed. Refresh status and check the latest version before offering it.";
      return;
    }
    reset();
    $("notice").textContent = "Could not verify access or connection. Reload to check the result before trying again.";
  } finally {
    busy = false;
    $("chooser").inert = list.inert = false;
    if (previous !== document.body && document.activeElement === document.body) {
      if (previous.isConnected && !previous.closest("[hidden]")) previous.focus();
      else if (!$("chooser").hidden) $("refresh").focus();
      else document.querySelector("a").focus();
    }
  }
}

function entry(runner) {
  const {project, reference, workspaceID, status} = runner;
  const target = {project, reference, workspaceID};
  const card = document.createElement("article");
  const active = status === "enrolled";
  card.append(node("small", active ? "Enrolled" : "Waiting for approval"),
    node("h2", project), node("p", "Reference ending in " + reference.slice(-6) +
      " · Expires at " + new Date(runner.until).toLocaleTimeString()));
  if (!active) {
    const form = document.createElement("form");
    form.autocomplete = "off";
    const label = node("label", "Full reference from the runner terminal");
    const input = document.createElement("input");
    label.htmlFor = input.id = "check-" + reference;
    input.required = true;
    input.spellcheck = false;
    input.autocapitalize = "none";
    const row = document.createElement("div");
    row.className = "row";
    const approve = node("button", "Approve connection");
    approve.className = "primary";
    input.oninput = () => input.setCustomValidity("");
    form.onsubmit = event => {
      event.preventDefault();
      if (input.value !== reference) {
        input.setCustomValidity("Check the full reference against the local runner.");
        input.reportValidity();
        return;
      }
      action(async () => {
        await post("runners/approve", target);
        await refresh();
      });
    };
    row.append(input, approve);
    form.append(node("p", "Confirm the workspace and project with the person running the command. Only approve a request you recognize."), label, row);
    card.append(form);
  }
  if (active && runner.checklists) {
    if (runner.task) showTask(card, target, runner.task);
    else chooseTask(card, target);
  }
  const stop = node("button", active ? "Revoke connection" : "Decline request");
  stop.className = "stop";
  stop.onclick = () => action(async () => {
    await post("runners/revoke", target);
    await refresh("Connection ended. ");
  });
  card.append(stop);
  return card;
}

async function refresh(message = "") {
  const workspaceID = workspace.value;
  list.replaceChildren();
  $("scope").textContent = "Workspace ID · " + workspaceID;
  const {runners} = await post("runners/list", {workspaceID});
  if (!csrf) return;
  list.replaceChildren(...runners.map(entry));
  $("notice").textContent = message + (runners.length ? "Status checked at " +
    new Date().toLocaleTimeString() + ". Refresh to check again." : "No connected runners or pending requests.");
}

workspace.onchange = $("refresh").onclick = () => action(() => refresh());
window.addEventListener("pagehide", reset);
new BroadcastChannel("workngn-team-session").onmessage = reset;
action(async () => {
  const session = await post("session/resume");
  csrf = session.csrf;
  const {workspaces} = await post("workspaces/list");
  if (!csrf) return;
  const owned = workspaces.filter(w => w.role === "owner");
  if (!owned.length) {
    reset();
    $("notice").textContent = "Only a workspace owner can manage runners. Return to your workspace to check your role.";
    return;
  }
  for (const w of owned) workspace.add(new Option(w.name, w.id));
  $("chooser").hidden = false;
  await refresh();
});

// All ticket and checklist text stays literal, including untrusted markup.
// Expose invisible control characters instead of applying their directions.
function literal(value) {
  return value.replaceAll("\\", "\\\\").replace(/[\u0000-\u0009\u000b-\u001f\u007f-\u009f\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/gu,
    c => "\\u" + c.charCodeAt(0).toString(16).padStart(4, "0"));
}

function taskButton(text, run, primary = false) {
  const button = node("button", text);
  if (primary) button.className = "primary";
  button.onclick = () => action(run);
  return button;
}

function details(ticketID, version, body) {
  const scope = node("div", "");
  scope.className = "snapshot";
  scope.append(node("strong", literal(ticketID)), node("p", "Version " + version), node("pre", literal(body)));
  return scope;
}

function chooseTask(card, target) {
  const panel = node("section", "");
  panel.append(node("h3", "Offline checklist"));
  const picker = node("div", "");
  panel.append(picker);
  card.append(panel);
  async function load(after = "") {
    const {tickets} = await post("tickets/list", {workspaceID:target.workspaceID, after, limit:"20"});
    if (!picker.isConnected) return;
    if (!tickets.length) {
      picker.replaceChildren(node("p", "No more tickets. Create a ticket in the workspace or refresh to start again."));
      return;
    }
    const label = node("label", "Choose a ticket");
    const select = document.createElement("select");
    select.id = label.htmlFor = "ticket-" + target.reference;
    const preview = node("div", "");
    select.add(new Option("Select a ticket…", ""));
    tickets.forEach(({id,body}, index) => {
      select.add(new Option(literal(id + " · " + body.slice(0, 55)), String(index)));
    });
    select.onchange = () => {
      preview.replaceChildren();
      if (select.value === "") return;
      const {id, version, body} = tickets[Number(select.value)];
      const offer = { ...target, action:"offline-checklist-v1", ticketID:id, version, body };
      preview.append(details(id, version, body),
        node("p", "Send this ID, version and ticket text to the local operator for " + target.project +
          ". They can read it even if they decline. Only offer text you can share."),
        node("p", "Approval makes one checkbox per nonblank line, plus scope and review steps. No ticket changes."),
        taskButton("Offer this version", async () => {
          await post("runners/offer", offer);
          await refresh();
        }, true));
    };
    picker.replaceChildren(label, select, preview);
    if (tickets.length === 20) picker.append(taskButton("Next tickets", () => load(tickets.at(-1).id)));
  }
  picker.append(taskButton("Choose ticket", () => load()));
}

function showTask(card, target, task) {
  const messages = {
    offered:"Waiting for local approval", authorized:"Waiting for the checklist",
    review:"Review checklist", reviewed:"Reviewed", discarded:"Discarded",
    saved:"Saved to ticket", denied:"The operator declined", expired:"Request expired", stale:"The ticket changed"
  };
  const panel = node("section", "");
  card.append(panel);
  panel.append(node("h3", messages[task.status] || "Unavailable"));
  if (task.status === "saved") {
    panel.append(node("p", "The checklist is in the ticket’s saved history. Reload the ticket to see it. Disconnecting keeps the saved copy."));
    return;
  }
  if (!task.body) {
    panel.append(node("p", "The ticket is unchanged by this request. Reconnect for another checklist."));
    return;
  }
  panel.append(details(task.ticketID, task.version, task.body));
  if (task.status === "reviewed") {
    const save = taskButton("Save to ticket", async () => {
      if (!agree.checked) return;
      await post("runners/save", {...target, requestID:task.id, ticketID:task.ticketID,
        version:task.version, result:task.result, decision:"save-to-ticket"});
      await refresh();
    }, true);
    save.disabled = true;
    const label = node("label", "");
    label.className = "consent";
    const agree = document.createElement("input");
    agree.type = "checkbox";
    agree.onchange = () => { save.disabled = !agree.checked; };
    label.append(agree, document.createTextNode("Share this checklist with everyone who can read this ticket, now or later."));
    panel.append(node("h4", "Reviewed checklist"), node("pre", literal(task.result)),
      node("p", "Private until saved. Decide before " + new Date(task.until).toLocaleTimeString() +
        " or revoke the connection to discard it."),
      node("p", "The first save records the workspace owner and time. This copy stays in ticket history after edits and disconnects. No channel post or ticket text changes."),
      label, save);
    return;
  }
  if (task.status !== "review") {
    panel.append(node("p", "Refresh status after the local decision. To cancel now, revoke this connection."));
    return;
  }
  panel.append(node("h4", "Returned checklist"), node("pre", literal(task.result)),
    node("p", "Review or discard this result. Neither choice changes the ticket or saves a copy."));
  const decide = async decision => {
    await post("runners/review", {...target, requestID:task.id, ticketID:task.ticketID,
      version:task.version, result:task.result, decision});
    await refresh();
  };
  const row = node("div", "");
  row.className = "row";
  row.append(taskButton("Mark reviewed", () => decide("reviewed"), true),
    taskButton("Discard result", () => decide("discarded")));
  panel.append(row);
}
