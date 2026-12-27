import { html } from "./ui.js";

// A filtered view can hide blockers, so resolve dependencies against the
// entire snapshot. Readiness is independent of any provider approval.
export function taskIndex(state) {
  const index = new Map();
  if (!state.plans?.length) return index;
  const items = new Map(state.items.map(item => [item.id, item]));
  for (const plan of state.plans) {
    for (const task of plan.tasks) {
      const blockers = task.dependsOn.map(id => items.get(id)).filter(t => t.status !== "done");
      const done = items.get(task.itemID).status === "done";
      index.set(task.itemID, {
        parent: items.get(plan.parentID), blockers, hasDependencies: task.dependsOn.length > 0,
        readiness: done ? "done" : blockers.length ? "waiting" : "ready",
      });
    }
  }
  // A task can be waiting itself while blocking other unfinished work.
  for (const task of index.values()) {
    if (task.readiness !== "waiting") continue;
    for (const blocker of task.blockers) index.get(blocker.id).blocking = true;
  }
  return index;
}

export function taskLinks(id, task) {
  const link = (item, role) => html`<a href="#item/${item.id}" data-task-for="${id}"
    title="${item.title}" aria-label="${role} ${item.id} · ${item.title}">${item.id}</a>`;
  return html`<div class="task-links">
    ${task.readiness === "ready" ? html`<span class="ready">Ready</span>` :
      task.readiness === "waiting" ? html`<span class="waiting">Waiting on
        ${task.blockers.map((item, i) => html`${i ? ", " : ""}${link(item,"Blocker")}`)}</span>` : ""}
    <span>Parent ${link(task.parent,"Parent")}</span>
  </div>`;
}
