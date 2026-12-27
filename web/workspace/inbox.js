import { html, icon } from "./ui.js";

const labels = { review: "Ready to review", stopped: "Stopped", reply: "Ready to reply", running: "Running" };

// Project only public navigation data. Prompts, review text, patches and
// approvals stay on the corresponding ticket or private review screen.
export function inboxGroups(state) {
  const groups = { review: [], stopped: [], reply: [], running: [], count: 0 };
  const projects = new Map(state.projects.map(p => [p.id, p.name]));
  const messages = new Map(state.messages?.map(m => [m.id, m.parentID || m.id]));
  const latest = rows => new Map(rows?.map(r => [r.itemID, r]));
  const tasks = latest(state.taskResults);
  const decisions = latest(state.taskResults?.filter(r => r.status !== "failed"));
  const handoffs = latest(state.handoffs);
  const checks = new Map(state.checklists?.map(r => [r.input.item.id, r]));
  const reviews = latest(state.reviews);
  for (const item of state.items) {
    const root = messages.get(item.messageID);
    function add(group, panel, name, note = "") {
      groups[group].push({
        id: item.id, title: item.title, project: projects.get(item.projectID), panel, name, note,
        thread: root && "#thread/" + root + "/" + item.messageID + "/review",
      });
      if (group !== "running") groups.count++;
    }
    function outcome(row, panel, name, note) {
      if (!row || row.replyID) return;
      if (row.status === "review") add("review", panel, name, note);
      if (row.status === "accepted" && root && !row.stale) add("reply", panel, name, note);
      if (row.status === "running") add("running", panel, name, note);
      if (row.status === "failed" || row.status === "interrupted") add("stopped", panel, name, note);
    }
    const task = tasks.get(item.id);
    const decision = decisions.get(item.id);
    const handoff = handoffs.get(item.id);
    const check = checks.get(item.id);
    const review = reviews.get(item.id);
    if (item.status === "review" && !task && !handoff && !check && !review) add("review", "", "Ticket review");
    if (check && !check.replyID) outcome({ status: check.acceptedAt ? "accepted" : "review" }, "check", "Local checklist");
    outcome(handoff, "handoff", "External answer", "User supplied, unverified");
    // A stopped revision can leave an older proposal available. Its subsequent
    // acceptance or sharing closes the failed attempt as well.
    if (task?.status === "failed" && decision?.status === "review") {
      add("stopped", "task", "Codex task", "Previous result available");
    } else {
      const current = task?.status === "failed" && decision ? decision : task;
      outcome(current, "task", "Codex task", state.codex?.unlocked ? "" : "Owner access required");
    }
    if (review) outcome(review, "review", "Git review " + review.ticketID,
      review.stale ? "Ticket changed" : review.edit || review.handoff ? "Open on Mac" : "");
  }
  return groups;
}

function entry(row) {
  const target = "#item/" + row.id + (row.panel ? "/" + row.panel : "");
  return html`<li>
    <a href="${target}" class="inbox-item">
      <span class="inbox-icon">${icon(({ task: "agent", handoff: "arrow", review: "code", check: "list" })[row.panel] || "ticket")}</span>
      <span><small>${row.project} · ${row.id}</small><strong>${row.title}</strong>
        <small>${row.name}${row.note ? " · " + row.note : ""}</small></span>
    </a>
    ${row.thread ? html`<a class="inbox-thread" data-source="${target}" href="${row.thread}" aria-label="Original thread for ${row.id}, ${row.name}">${icon("thread")}Thread</a>` : ""}
  </li>`;
}

export function inbox(groups, selected) {
  const filter = Object.hasOwn(labels, selected) ? selected : "all";
  const total = groups.count + groups.running.length;
  if (!total) return html`<div class="empty"><h2>Inbox clear</h2><p>Reviews, stopped tasks and replies from all projects appear here.</p></div>`;
  return html`<div class="inbox">
    <nav aria-label="Filter inbox">
      ${Object.entries({ all: "All", ...labels }).map(([key, label]) => html`
        <a href="${key === "all" ? "#inbox" : "#inbox/" + key}" ${filter === key ? 'aria-current=page' : ""}>
          ${label} <span>${key === "all" ? total : groups[key].length}</span>
        </a>`)}
    </nav>
    ${Object.entries(labels).map(([key, label]) => {
      if (filter !== "all" && filter !== key) return "";
      const rows = groups[key];
      if (!rows.length) return filter === key ? html`<p>No items in this group.</p>` : "";
      return html`<section class="inbox-${key}">
        <h2>${label} <span>${rows.length}</span></h2>
        <ul>${rows.map(entry)}</ul>
      </section>`;
    })}
  </div>`;
}
