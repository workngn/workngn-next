"use strict";

const $ = selector => document.querySelector(selector);
const form = $("#create");
const dialog = $("dialog");
const statuses = { backlog: "Backlog", running: "Running", review: "Needs review", accepted: "Accepted", failed: "Failed" };
let tickets = [];
let filter = "all";
let busy = false;
let workspaceID;
let restarted = false;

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
    element("span", "demo", "Demo")), element("h1", "", t.title));
  if (t.description) article.append(element("p", "description", t.description));
  if (t.status === "review" || t.status === "accepted") {
    article.append(review(t, path));
  } else if (t.status === "running") {
    article.append(element("p", "explain", "Writing the local brief. Refresh to check progress."));
  } else {
    const runner = $(".runner").cloneNode(true);
    runner.querySelector("p").textContent = "Commits " + path +
      " on a new local branch from HEAD. Leaves your checkout untouched. No AI calls.";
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
  $("#submit").disabled = busy || restarted || !workspaceID;
  const button = $("#ticket button");
  if (button) button.disabled = busy || restarted;
}

async function request(url, data) {
  if (busy || (data && restarted)) return;
  setBusy(true);
  const creating = url === "/api/tickets";
  const connection = $(".connection");
  $("#error").hidden = true;
  connection.textContent = url.endsWith("/run") ? "Running demo…" : "Updating…";
  if (url.endsWith("/run")) $("#ticket button").textContent = "Running demo…";
  if (creating) $("#title").readOnly = $("#description").readOnly = true;
  try {
    const response = await fetch(url, data && {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Workspace-ID": workspaceID },
      body: JSON.stringify(data)
    });
    const state = await response.json();
    if (!response.ok) throw new Error(state.error || "Could not update the workspace.");
    if (!state.workspaceID || (workspaceID && workspaceID !== state.workspaceID)) {
      restarted = true;
      throw new Error("Workngn restarted. Copy any draft and reload this tab to verify the project.");
    }
    workspaceID = state.workspaceID;
    connection.textContent = "Local workspace";
    connection.classList.add("online");
    $("#project").textContent = state.project.name;
    $(".branch").hidden = false;
    $("#branch-name").textContent = state.project.branch || "Detached HEAD";
    $("#head").textContent = state.project.head.slice(0, 8);
    $("#providers").replaceChildren(...state.providers.filter(p => p.id !== "demo").map(p =>
      element("li", "", p.name, element("span", p.available ? "found" : "", p.available ? "Installed" : "Not found"))));
    tickets = (state.tickets || []).reverse();
    if (creating) {
      form.reset();
      draftChanged();
      filter = "all";
      $("#search").value = "";
      location.hash = response.headers.get("X-Ticket-ID") || tickets[0].id;
      $("#queue").scrollTop = 0;
    }
    render();
    if (data) {
      $("main").scrollTop = 0;
      $("main").focus();
    }
  } catch (error) {
    if (url.endsWith("/run") && selected()) renderTicket(selected());
    connection.textContent = "Refresh needed";
    connection.classList.remove("online");
    $("#error").textContent = error.message;
    $("#error").hidden = false;
    if (location.hash === "#tickets") {
      history.replaceState(null, "", location.pathname);
      document.body.classList.remove("queue-open");
    }
    $("main").scrollTop = 0;
  } finally {
    $("#loading").hidden = true;
    $("#title").readOnly = $("#description").readOnly = false;
    setBusy(false);
  }
}

function draftChanged() {
  $("#example").hidden = !!($("#title").value || $("#description").value);
  $("#title").setCustomValidity("");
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
  request("/api/tickets", { title, description: $("#description").value, provider: "demo" });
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
  if (event.key !== "/" || event.target.matches("input,textarea") || dialog.open ||
      event.metaKey || event.ctrlKey || event.altKey || !$("#search").offsetWidth) return;
  event.preventDefault();
  $("#search").focus();
};
window.onhashchange = () => {
  dialog.close();
  render();
  $("main").scrollTop = 0;
  if (location.hash === "#tickets") $("#queue-title").focus();
  else if (!form.hidden) $("#title").focus();
  else $("main").focus();
};
$("#refresh").onclick = () => request("/api/state");
request("/api/state");
