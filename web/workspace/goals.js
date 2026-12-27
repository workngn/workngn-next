import { routingControl } from "./goal-routing.js";
import { goalTasks } from "./goal-tasks.js";
import { goalTools } from "./goal-jobs.js";
import { badge, html, priorities } from "./ui.js";

// Only project ticket metadata and the inbox's safe navigation labels appear here.
export function goals(state, projectID, tasks, groups) {
  const items = new Map(state.items.filter(i => i.projectID === projectID).map(i => [i.id, i]));
  const plans = state.plans?.filter(p => items.has(p.parentID));
  if (!plans?.length) return html`<div class="empty"><h2>No goals yet</h2>
    <p>Open a ticket in the list and choose Start blank plan to create its subtasks.</p>
    <a href="#project/${projectID}/list">Open tickets</a></div>`;

  const route = routingControl(state, items, tasks);
  const codex = goalTasks(state, items, tasks);
  const tools = goalTools(state, tasks);
  const names = new Map(state.agents.map(a => [a.id, a.name]));
  const parents = new Set(plans.map(plan => plan.parentID));
  const totals = { ready: 0, waiting: 0, done: 0, reviews: 0 };
  const counts = new Map(), actions = new Map();
  for (const [group, label] of Object.entries({review:"Review", stopped:"Stopped", running:"Running", reply:"Reply"})) {
    for (const row of groups[group]) {
      if (!items.has(row.id) || !(parents.has(row.id) || tasks.has(row.id))) continue;
      if (group === "review") totals.reviews++;
      if (row.panel === "review" && tasks.has(row.id) && group !== "reply" && tools.local(row.id)) continue;
      if (!actions.has(row.id)) actions.set(row.id, []);
      const target = "#item/" + row.id + (row.panel ? "/" + row.panel : "");
      const via = row.panel === "task" && tasks.has(row.id) ? "/goal" : "";
      actions.get(row.id).push(html`<a href="${target}${via}">${label} · ${row.name}${row.note ? " · " + row.note : ""}</a>`);
    }
  }
  for (const {id, assigneeID} of items.values()) {
    if (!tasks.has(id)) continue;
    const { readiness } = tasks.get(id);
    totals[readiness]++;
    if (names.has(assigneeID) && readiness === "ready") {
      counts.set(assigneeID, (counts.get(assigneeID) || 0) + 1);
    }
  }

  function links(ids) {
    return ids.map(id => html`<a href="#item/${id}" title="${items.get(id).title}">${id}</a>`);
  }
  function row({itemID, dependsOn}) {
    const {title, status, assigneeID, priority} = items.get(itemID);
    const {readiness, blockers} = tasks.get(itemID);
    const load = counts.get(assigneeID);
    const owner = assigneeID === "me" ? "You" : names.get(assigneeID) || "Unassigned";
    return html`<li data-subtask="${itemID}">
      <div><strong><a href="#item/${itemID}">${itemID} · ${title}</a></strong>
        <span>${owner} · <span class="priority ${priority}">${priorities[priority] || "Normal"} priority</span>${readiness === "ready" && load > 1 ? html`<b> · ${load} ready tasks</b>` : ""}</span>
      </div>
      <div>${badge(status)}
        ${readiness === "ready" ? html`<span class="goal-ready">${status === "backlog" && !tools.local(itemID) ? "Ready" : "Dependencies clear"}</span>` : ""}
        ${blockers.length ? html`<b>${status === "done" ? "Recheck dependencies" : "Waiting on"} ${links(blockers.map(t => t.id))}</b>` : ""}
        ${dependsOn.length > blockers.length ? html`<span>Finished ${links(dependsOn.filter(id => items.get(id).status === "done"))}</span>` : ""}
      </div>
      ${codex.action(itemID)}
      ${tools.action(itemID)}
      ${actions.has(itemID) ? html`<div class="goal-actions">${actions.get(itemID)}</div>` : ""}
    </li>`;
  }
  return html`<div class="goals">
    <strong>${totals.ready} ready · ${totals.waiting} waiting · ${totals.done} done · ${totals.reviews} to review</strong>
    <p>Ready means all dependencies are done. Open a ticket to review work or change assignments. Nothing starts automatically.</p>
    ${state.reviewAvailable ? html`<p class="goal-limit"><strong>${tools.free} of ${state.localJobLimit} offline workers free</strong>
      Local demo profiles label assignments. The built-in writer formats ticket text into a Git brief without running instructions or a model.</p>`
      : html`<p>Prepare an offline checklist from a ready ticket’s thread. Open a checkout in Git Review to prepare Git briefs in its separate project workspace.</p>`}
    ${codex.header}
    ${plans.map(plan => {
      const parent = items.get(plan.parentID);
      const total = plan.tasks.length;
      const done = plan.tasks.filter(t => items.get(t.itemID).status === "done").length;
      return html`<section aria-labelledby="goal-${parent.id}">
        <header>
          <h2 id="goal-${parent.id}"><a href="#item/${parent.id}">${parent.id} · ${parent.title}</a></h2>
          ${badge(parent.status)}
          <span>${done} of ${total} done</span>
          ${route(plan)}
          ${tools.control(plan)}
        </header>
        <progress aria-labelledby="goal-${parent.id}" value="${done}" max="${total}"></progress>
        ${parent.status === "done" && done < total ? html`<b>Goal marked done with open subtasks. <a href="#item/${parent.id}">Check goal</a></b>` : ""}
        ${done === total && parent.status !== "done" ? html`<a href="#item/${parent.id}">Review goal for completion</a>` : ""}
        ${actions.has(parent.id) ? html`<div class="goal-actions">${actions.get(parent.id)}</div>` : ""}
        <ul>${plan.tasks.map(row)}</ul>
      </section>`;
    })}
  </div>`;
}
