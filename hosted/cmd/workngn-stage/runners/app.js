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
  catch {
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
  card.append(node("small", active ? "Enrolled · status only" : "Waiting for approval"),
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
