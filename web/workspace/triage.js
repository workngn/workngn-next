import { dependencies, goalLabels, viewControls } from "./project-views.js";
import { taskIndex } from "./readiness.js";
import { html, icon, options, priorities, statuses } from "./ui.js";

const normalized = text => text.normalize().toLowerCase();

export function matches(item, filters, tasks) {
  const task = tasks?.get(item.id);
  if (filters.goal && filters.goal !== task?.parent.id) return false;
  if (filters.readiness && filters.readiness !== task?.readiness) return false;
  if (filters.dependency === "blocking" && !task?.blocking) return false;
  if (filters.dependency === "dependent" && !task?.hasDependencies) return false;
  if (filters.dependency === "independent" && task?.hasDependencies !== false) return false;
  const { assignee, priority, status, query } = filters;
  if (assignee && assignee !== (item.assigneeID || "unassigned")) return false;
  if (priority && priority !== item.priority) return false;
  if (status && status !== item.status) return false;
  if (!query?.trim()) return true;
  const text = normalized([item.id, item.title, item.description].join(" "));
  return normalized(query.trim()).split(/\s+/).every(word => text.includes(word));
}

function active(filters) {
  return Object.values(filters).some(value => value.trim());
}

export function ticketControls(state, project, filters, count, total) {
  if (!total && !active(filters)) {
    return state.reviewAvailable ? "" : html`<div class="result-count">${viewControls(state, project)}</div>`;
  }
  const agents = Object.fromEntries(state.agents.map(agent => [agent.id, agent.name + " (agent)"]));
  const assignees = { [state.user.id]: state.user.name, unassigned: "Unassigned", ...agents };
  const goals = goalLabels(state, project);
  const hasPlans = Object.keys(goals).length > 0;
  const personalPlans = !state.reviewAvailable && (hasPlans || filters.dependency);
  function select(name, label, values) {
    return html`<label>${label}
      <select name="${name}" id="ticket-${name}">${options({ "": "Any", ...values }, filters[name])}</select>
    </label>`;
  }
  return html`<div class="triage" role="search" aria-label="Filter project tickets">
    <label>Search
      <span>${icon("search")}<input type="search" id="ticket-search" name="query" autocomplete="off"
        placeholder="Find tickets" value="${filters.query}" aria-describedby="ticket-hint"></span>
    </label>
    <span id="ticket-hint" class="sr">Search by ID, title or description. Press Enter to focus the first match or a button to reset filters if there are no matches.</span>
    ${select("assignee", "Assignee", assignees)}
    ${select("status", "Status", statuses)}
    ${select("priority", "Priority", priorities)}
    ${personalPlans ? html`${select("goal", "Linked goal", goals)}
      ${select("dependency", "Dependencies", dependencies)}` : ""}
    ${hasPlans || filters.readiness ? select("readiness", "Subtasks", {ready:"Ready", waiting:"Waiting"}) : ""}
    <div class="result-count">
      <span id="ticket-count" role="status" aria-atomic="true">${summary(count, total)}</span>
      <button type="button" id="ticket-reset" ${active(filters) ? "" : "hidden"}>Clear filters</button>
      ${hasPlans ? html`<span class="ready-note">Ready means all dependencies are done. Runs still need approval.</span>` : ""}
      ${viewControls(state, project)}
    </div>
  </div>`;
}

function summary(count, total) {
  return count + " of " + total + (total === 1 ? " ticket" : " tickets");
}

// Keep the current search in this tab, separate from drafts and shared state.
// Update only results so typing never replaces the active input or selection.
export function setupTriage(view, context, renderResults) {
  const byProject = new Map();
  function update(controls) {
    const { project, layout } = controls.closest(".tickets").dataset;
    const filters = Object.fromEntries([...controls.querySelectorAll("[name]")].map(el => [el.name, el.value]));
    byProject.set(project, filters);
    const { state } = context;
    const items = state.items.filter(item => item.projectID === project);
    const tasks = taskIndex(state);
    const visible = items.filter(item => matches(item, filters, tasks));
    controls.querySelector("#ticket-count").textContent = summary(visible.length, items.length);
    controls.querySelector("#ticket-reset").hidden = !active(filters);
    // Preserve the empty project's first-ticket actions while preparing a preset.
    if (items.length) view.querySelector(".ticket-results").innerHTML = renderResults(state, visible, layout === "board", tasks, filters);
  }
  view.addEventListener("input", event => {
    const controls = event.target.closest(".triage");
    if (controls) update(controls);
  });
  view.addEventListener("click", event => {
    const keepGoal = event.target.id === "ticket-show-goal";
    if (!keepGoal && event.target.id !== "ticket-reset") return;
    const controls = event.target.closest(".tickets").querySelector(".triage");
    for (const field of controls.querySelectorAll("[name]")) {
      if (!keepGoal || field.name !== "goal") field.value = "";
    }
    update(controls);
    controls.querySelector("#ticket-search").focus();
  });
  view.addEventListener("keydown", event => {
    if (event.target.id === "ticket-search" && event.key === "Enter" && !event.isComposing) {
      event.preventDefault();
      (view.querySelector(".ticket, #ticket-show-goal") || view.querySelector("#ticket-reset"))?.focus();
    }
  });
  return byProject;
}
