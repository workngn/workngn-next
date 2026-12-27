"use strict";

const $ = selector => document.querySelector(selector);
const form = $("#create");
const dialog = $('dialog[aria-labelledby="confirm-title"]');
const statuses = { backlog: "Backlog", running: "Running", review: "Needs review", accepted: "Accepted", failed: "Failed" };
let tickets = [];
let filter = "all";
let busy = false;
let workspaceID;
let restarted = false;

// The server prints a one-time fragment. Remove it before any navigation.
function takeConnection() {
  if (!location.hash.startsWith("#connect=")) return;
  const code = location.hash.slice("#connect=".length);
  history.replaceState(null, "", location.pathname);
  return code;
}
const ownerKey = "workngn.owner";
let owner;
// First read the workspace anonymously. A different service may be listening
// on this port after a restart, so never send it a saved owner key.
function restoreOwner() {
  try {
    const saved = JSON.parse(sessionStorage.getItem(ownerKey));
    if (saved?.workspaceID === workspaceID) return saved.key;
    sessionStorage.removeItem(ownerKey);
  } catch { /* The demo also works without session storage. */ }
}
const consent = $("#consent");
const codexOption = $("#codex-choice input");
let codex = {};
let pendingRun;
let watch;
let navigation = 0;
let revision = 0;

function accountStatus() {
  if (!codex.enabled) return "Codex is off. To connect a dedicated profile, start Workngn with -codex-bin and -codex-home.";
  if (!codex.unlocked) return "Open the private link from the server terminal. Restart Workngn for a fresh link.";
  if (!codex.ready) return codex.message || "Sign in with the local Codex profile, then check again.";
  return "ChatGPT " + codex.plan + " · Ready · Account fingerprint " + codex.account;
}

function updateAccount() {
  $("#account").textContent = $(".account").textContent = accountStatus();
  $("#codex-choice").hidden = !codex.enabled;
  codexOption.disabled = !codex.ready || !codex.unlocked;
  for (const button of document.querySelectorAll(".check")) {
    button.hidden = !codex.enabled || !codex.unlocked;
    button.onclick = () => request("/api/codex/check", {});
  }
}

function codexActions(t) {
  if (t.status === "running") {
    const section = element("section", "section", element("h2", "", "Writing the brief"),
      element("p", "explain", "Codex is running. Stopping cannot undo any usage or charges."));
    if (t.runID && codex.unlocked) {
      section.append(action("Stop run", () => request("/api/tickets/" + t.id + "/cancel", { runID: t.runID })));
    } else if (!codex.unlocked) section.append(element("p", "explain", accountStatus()));
    return section;
  }
  if (pendingRun === t.id) return element("p", "explain", "Checking run status…");
  const section = element("section", "section", element("h2", "", "Codex brief writer"),
    element("p", "explain", accountStatus()));
  if (pendingRun || tickets.some(ticket => ticket.status === "running")) {
    section.append(element("p", "explain", "Wait for the current run to finish before previewing this ticket."));
  } else if (codex.ready && codex.unlocked) {
    section.append(element("p", "explain", "Preview checks the model without submitting ticket text. " +
      "After approval, Codex writes a Markdown brief. ChatGPT usage limits or charges may apply."),
      action("Preview request", () => request("/api/tickets/" + t.id + "/preview", {})));
  } else if (codex.unlocked) {
    section.append(action("Check Codex", () => request("/api/codex/check", {})));
  }
  return section;
}

function previewRequest(preview) {
  const t = selected();
  const expires = Date.parse(preview.expiresAt);
  if (!t || !codex.unlocked || !codex.ready || t.provider !== "codex" || t.id !== preview.ticketID || !preview.approval ||
      !preview.base || !preview.prompt || !preview.model || !preview.instructions ||
      !Number.isFinite(expires) || !preview.account || preview.account !== codex.account ||
      !preview.plan || preview.plan !== codex.plan || !preview.version || preview.version !== codex.version) {
    throw new Error("The Codex setup or ticket changed. Choose Check Codex, then preview the request again.");
  }
  $("#scope").textContent = t.id + " · Send only the ticket and instructions below to OpenAI for a text brief. " +
    "Workngn commits it to docs/tasks/" + t.id + ".md on a separate local branch.";
  const fields = {
    Account: "ChatGPT " + preview.plan + " · " + preview.account,
    Model: preview.model + " · Codex " + preview.version,
    Base: preview.base
  };
  $("#consent dl").replaceChildren(...Object.entries(fields).flatMap(([key, value]) =>
    [element("dt", "", key), element("dd", "", value)]));
  $("#instructions").textContent = preview.instructions;
  $("#prompt").textContent = preview.prompt;
  const approve = $("#approve");
  function valid() {
    const active = Date.now() < expires;
    approve.disabled = !active;
    $("#expires").textContent = active ?
      "Approve once before " + new Date(expires).toLocaleTimeString() + " local time." :
      "This preview expired. Cancel and preview the ticket again.";
    return active;
  }
  valid();
  const timer = setTimeout(valid, Math.max(0, expires - Date.now()));
  consent.onclose = () => {
    clearTimeout(timer);
    approve.onclick = null;
    approve.disabled = true;
    $("#prompt").textContent = "";
    $("#instructions").textContent = "";
  };
  approve.onclick = () => {
    if (!consent.open || !valid() || pendingRun || restarted || selected() !== t) return;
    consent.close();
    runCodex(t.id, preview.approval);
  };
  consent.showModal();
  consent.scrollTop = 0;
}
$("#dismiss").onclick = () => consent.close();

// The run POST can take minutes. Observe its state independently so Stop works
// both here and after a reload. Never retry a submitted approval automatically.
async function runCodex(id, approval) {
  pendingRun = id;
  render();
  observeRun();
  try {
    await api("/api/tickets/" + id + "/run", { approval, approved: true });
  } catch (error) {
    showError(error);
  } finally {
    pendingRun = undefined;
    observeRun(true);
  }
}

function observeRun(final = false) {
  clearTimeout(watch);
  if (restarted || (!final && !pendingRun && !tickets.some(t => t.status === "running"))) return;
  watch = setTimeout(() => {
    if (busy || consent.open || dialog.open) observeRun(final);
    else request("/api/state", undefined, true);
  }, final ? 100 : 900);
}

async function api(url, data, key = owner) {
  const headers = {};
  if (key) headers["X-Workngn-Owner"] = key;
  if (data) {
    headers["Content-Type"] = "application/json";
    headers["X-Workspace-ID"] = workspaceID;
  }
  const response = await fetch(url, {
    method: data ? "POST" : "GET", headers, body: JSON.stringify(data), redirect: "error"
  });
  const state = await response.json().catch(() => {
    throw new Error("Could not read the workspace response. Refresh before trying again.");
  });
  if (!response.ok) throw new Error(state.error || "Could not update the workspace.");
  if (!url.endsWith("/preview")) {
    if (!state.workspaceID || (workspaceID && workspaceID !== state.workspaceID)) {
      restarted = true;
      throw new Error("Workngn restarted. Copy any draft and reload this tab to verify the project.");
    }
    workspaceID = state.workspaceID;
  }
  return { state, createdID: response.headers.get("X-Ticket-ID") };
}

async function unlock(code) {
  const key = crypto.randomUUID();
  const { state } = await api("/api/codex/unlock", { code }, key);
  if (!state.codex?.unlocked) throw new Error("Codex is still locked. Check the local server terminal.");
  owner = key;
  try {
    sessionStorage.setItem(ownerKey, JSON.stringify({ workspaceID, key }));
  } catch {
    showError(new Error("Session storage is unavailable. Reloading will lock Codex."));
  }
  return state;
}

function showError(error) {
  $(".connection").textContent = "Refresh needed";
  $(".connection").classList.remove("online");
  $("#error").textContent = error.message;
  $("#error").hidden = false;
  if (location.hash === "#tickets") {
    history.replaceState(null, "", location.pathname);
    document.body.classList.remove("queue-open");
  }
  $("main").scrollTop = 0;
}

function element(tag, className, ...children) {
  const node = document.createElement(tag);
  node.className = className;
  node.append(...children);
  return node;
}

function selected() {
  if (location.hash === "#new") return;
  return tickets.find(t => "#" + t.id === location.hash) || tickets[0];
}

function badge(ticket) {
  return element("span", "status " + ticket.status, statuses[ticket.status]);
}

function renderQueue() {
  const query = $("#search").value.trim().toLowerCase();
  const matches = tickets.filter(t => (filter === "all" || t.status === filter)
    && (t.id + " " + t.title + " " + t.description).toLowerCase().includes(query));
  $("#count").textContent = tickets.length;
  for (const button of document.querySelectorAll("[data-filter]")) {
    button.setAttribute("aria-pressed", button.dataset.filter === filter);
  }
  const current = selected();
  const items = matches.map(t => {
    const link = element("a", "item", element("div", "row", element("code", "", t.id), badge(t)),
      element("strong", "", t.title));
    link.href = "#" + t.id;
    if (t === current) link.setAttribute("aria-current", "page");
    return link;
  });
  if (!items.length && workspaceID) {
    items.push(element("div", "empty",
      element("strong", "", tickets.length ? "No matching tickets" : "No tickets yet"),
      element("p", "", tickets.length ? "Try another search or filter." : "Create a ticket to see it here.")));
  }
  $("#queue").replaceChildren(...items);
}

function action(label, onClick) {
  const button = element("button", "primary", label);
  button.onclick = onClick;
  button.disabled = busy || restarted;
  return element("div", "actions", button);
}

function review(ticket, path) {
  const accepted = ticket.status === "accepted";
  const diff = element("pre", "");
  diff.tabIndex = 0;
  diff.setAttribute("aria-label", "Git diff");
  for (const line of ticket.patch.replace(/\n$/, "").split("\n")) {
    const kind = line.startsWith("@@") ? "hunk" : /^(\+\+\+ |--- )/.test(line) ? "meta"
      : line.startsWith("+") ? "add" : line.startsWith("-") ? "remove" : "meta";
    diff.append(element("span", kind, line));
  }
  const section = element("section", "section",
    element("h2", "", accepted ? "Accepted locally" : "Review changes"),
    element("p", "explain", accepted ? "The commit stays on its own branch. Nothing was merged or pushed." :
      "Check the local brief before accepting. Your checkout stays unchanged."),
    element("p", "explain", "Base ", element("code", "", ticket.base.slice(0, 8)),
      " → Commit ", element("code", "", ticket.commit.slice(0, 8))),
    element("div", "patch", element("code", "path", path), diff));
  if (!accepted && ticket.provider === "codex" && !codex.unlocked) {
    section.append(element("p", "explain", accountStatus()));
    return section;
  }
  if (!accepted) section.append(action("Accept result", () => {
    $("#confirm-text").textContent = "Mark " + ticket.id +
      " as accepted locally. This won’t merge or push the commit.";
    $("#confirm-text").append(element("code", "", ticket.commit));
    $("#confirm").onclick = () => {
      dialog.close();
      request("/api/tickets/" + ticket.id + "/accept", { commit: ticket.commit });
    };
    dialog.showModal();
  }));
  return section;
}

function renderTicket(t) {
  const article = $("#ticket");
  const path = "docs/tasks/" + t.id + ".md";
  article.replaceChildren(element("div", "ticket-meta", element("code", "", t.id), badge(t),
    element("span", "demo", t.provider === "codex" ? "Codex" : "Demo")), element("h1", "", t.title));
  if (t.description) article.append(element("p", "description", t.description));
  if (t.status === "review" || t.status === "accepted") {
    article.append(review(t, path));
  } else if (t.provider === "codex") {
    article.append(codexActions(t));
  } else if (t.status === "running") {
    article.append(element("p", "explain", "Writing the local brief. Refresh to check progress."));
  } else if (t.provider === "demo") {
    const runner = element("div", "runner", $(".terminal").cloneNode(true),
      element("div", "", element("strong", "", "Local brief writer"),
        element("p", "", "Commits " + path +
          " on a new local branch from HEAD. Leaves your checkout untouched. No AI calls.")));
    article.append(runner, action(t.status === "failed" ? "Retry demo" : "Run demo", () => {
      request("/api/tickets/" + t.id + "/run", {});
    }));
  }
  if (t.log) {
    const hashes = t.commit ? "\n\nBase    " + t.base + "\nCommit  " + t.commit : "";
    const log = element("details", "", element("summary", "", "Run log"), element("pre", "", t.log + hashes));
    log.open = t.status === "failed";
    article.append(log);
  }
}

function render() {
  document.body.classList.toggle("queue-open", location.hash === "#tickets");
  renderQueue();
  const ticket = selected();
  form.hidden = !workspaceID || !!ticket;
  $("#ticket").hidden = !ticket;
  if (ticket) renderTicket(ticket);
}

function setBusy(value) {
  busy = value;
  $("#refresh").disabled = busy;
  $("#submit").disabled = busy || restarted || !workspaceID || (codexOption.checked && codexOption.disabled);
  for (const check of document.querySelectorAll(".check")) check.disabled = busy || restarted;
  const button = $("#ticket button");
  if (button) button.disabled = busy || restarted;
}

async function request(url, data, watching = false, code) {
  if (busy || (data && restarted)) return;
  const current = ++revision;
  const page = navigation;
  const firstLoad = !workspaceID;
  const creating = url === "/api/tickets";
  const connection = $(".connection");
  if (!watching) {
    setBusy(true);
    $("#error").hidden = true;
    connection.textContent = url.endsWith("/run") ? "Running demo…" : "Updating…";
  }
  if (url.endsWith("/run")) $("#ticket button").textContent = "Running demo…";
  if (creating) $("#title").readOnly = $("#description").readOnly = true;
  try {
    const result = await api(url, data);
    if (current !== revision) return;
    let state = result.state;
    const active = watching && state.tickets.find(t => t.status === "running");
    if (active && tickets.some(t => t.id === active.id && t.status === active.status && t.runID === active.runID)) {
      observeRun();
      return;
    }
    if (url.endsWith("/preview")) {
      connection.textContent = "Local workspace";
      if (page === navigation) previewRequest(state);
      return;
    }
    if (code && state.codex?.enabled) {
      try {
        state = await unlock(code);
      } catch (error) {
        showError(error);
      }
    }
    if (!code && firstLoad && state.codex?.enabled) {
      owner = restoreOwner();
      if (owner) state = (await api("/api/state")).state;
    }
    codex = state.codex || {};
    updateAccount();
    connection.textContent = "Local workspace";
    connection.classList.add("online");
    $("#project").textContent = state.project.name;
    $(".branch").hidden = false;
    $("#branch-name").textContent = state.project.branch || "Detached HEAD";
    $("#head").textContent = state.project.head.slice(0, 8);
    $("#providers").replaceChildren(...state.providers.filter(p => p.id !== "demo").map(p =>
      element("li", "", p.name, element("span", p.available ? "found" : "", p.available ? "On PATH" : "Off PATH"))));
    tickets = (state.tickets || []).reverse();
    if (creating) {
      form.reset();
      draftChanged();
      filter = "all";
      $("#search").value = "";
      location.hash = result.createdID || tickets[0].id;
      $("#queue").scrollTop = 0;
    }
    render();
    if (data) {
      $("main").scrollTop = 0;
      $("main").focus();
    }
    if (watching) observeRun();
  } catch (error) {
    if (current !== revision) return;
    if (url.endsWith("/run") && selected()) renderTicket(selected());
    showError(error);
  } finally {
    if (current === revision) {
      $("#loading").hidden = true;
      $("#title").readOnly = $("#description").readOnly = false;
      setBusy(false);
      if (!watching) observeRun();
    }
  }
}

function draftChanged() {
  $("#example").hidden = !!($("#title").value || $("#description").value);
  $("#title").setCustomValidity("");
  setBusy(busy);
}

form.oninput = draftChanged;
window.onbeforeunload = event => {
  if ($("#title").value || $("#description").value) {
    event.preventDefault();
    event.returnValue = true;
  }
};
$("#example").onclick = () => {
  $("#title").value = "Improve the first-run experience";
  $("#description").value = "Help new teammates open a project and create their first ticket.\n\nCheck the flow on desktop and mobile with an empty queue.";
  draftChanged();
  $("#title").focus();
};
form.onsubmit = event => {
  event.preventDefault();
  const title = $("#title").value.trim();
  if (!title || [...title].length > 300) {
    $("#title").setCustomValidity("Enter a title between 1 and 300 characters.");
    $("#title").reportValidity();
    return;
  }
  if (codexOption.checked && codexOption.disabled) return;
  request("/api/tickets", { title, description: $("#description").value, provider: form.elements.provider.value });
};
$("#cancel").onclick = () => dialog.close();
$("#search").oninput = renderQueue;
for (const button of document.querySelectorAll("[data-filter]")) {
  button.onclick = () => {
    filter = button.dataset.filter;
    renderQueue();
  };
}
document.onkeydown = event => {
  if (event.key !== "/" || event.target.matches("input,textarea") || dialog.open || consent.open ||
      event.metaKey || event.ctrlKey || event.altKey || !$("#search").offsetWidth) return;
  event.preventDefault();
  $("#search").focus();
};
window.onhashchange = () => {
  navigation++;
  dialog.close();
  consent.close();
  const code = takeConnection();
  if (code) {
    if (busy) showError(new Error("Wait for the current operation, then reopen the private link."));
    else request("/api/state", undefined, false, code);
  }
  render();
  $("main").scrollTop = 0;
  if (location.hash === "#tickets") $("#queue-title").focus();
  else if (!form.hidden) $("#title").focus();
  else $("main").focus();
};
$("#refresh").onclick = () => request("/api/state");
request("/api/state", undefined, false, takeConnection());
