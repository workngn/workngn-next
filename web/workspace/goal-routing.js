import { taskIndex } from "./readiness.js";
import { canRequest, remaining } from "./request-limit.js";
import { monitor } from "./task-monitor.js";
import { html, options, statuses } from "./ui.js";

function available(item, task, active) {
  return !item.assigneeID && item.status === "backlog" && task.readiness === "ready" &&
    task.parent.status !== "done" && !active.has(item.id);
}

export function routingControl(state, items, tasks) {
  if (state.reviewAvailable) return () => "";
  const active = monitor.active(state);
  return plan => {
    if (!state.planRevisions?.[plan.parentID] ||
        !plan.tasks.some(({itemID}) => available(items.get(itemID), tasks.get(itemID), active))) return "";
    return state.agents.length ? html`<button data-route-goal="${plan.parentID}" aria-haspopup="dialog">Assign ready tasks…</button>`
      : html`<a href="#agents">Create an agent</a>`;
  };
}

function capacity({codex}, active) {
  if (!codex?.unlocked || !codex.ready) return "Codex needs setup in Agents. You can still assign tickets.";
  const limit = codex.taskLimit ?? 1;
  const status = !canRequest(codex) ? "Requests unavailable" : active.size >= limit ? "Busy" : "Ready for preview";
  return ["Shared Codex profile", status, active.size + " of " + limit + " active", remaining(codex)].filter(Boolean).join(" · ");
}

export function setupGoalRouting({ view, modal, context, error }) {
  view.addEventListener("click", event => {
    const trigger = event.target.closest("[data-route-goal]");
    if (!trigger || modal.open) return;
    const { state } = context;
    const parentID = trigger.dataset.routeGoal;
    const parent = state.items.find(item => item.id === parentID);
    const tasks = taskIndex(state);
    const active = monitor.active(state);
    const work = new Map(state.agents.map(agent => [agent.id, []]));
    const ready = [];
    const revisions = {};
    for (const item of state.items) {
      if (item.projectID !== parent.projectID) continue;
      if (state.planRevisions[item.id]) revisions[item.id] = state.planRevisions[item.id];
      const task = tasks.get(item.id);
      if (!task || item.status === "done") continue;
      if (task.parent.id === parentID && available(item, task, active)) ready.push(item);
      work.get(item.assigneeID)?.push(item);
    }
    const labels = { "": "Leave unassigned" };
    for (const agent of state.agents) labels[agent.id] = agent.name;
    const hasCodex = state.agents.some(a => a.provider === "codex");
    function current(item) {
      const task = tasks.get(item.id);
      const status = active.has(item.id) ? "Running" : task.parent.status === "done" ? "Goal closed"
        : task.readiness === "waiting" ? "Waiting" : item.status === "backlog" ? "Ready" : statuses[item.status];
      return html`<small>${item.id} · ${status} · ${item.title}</small>`;
    }
    modal.innerHTML = html`<form class="check-form goal-routing">
      <h2 tabindex="-1">Assign ready tasks</h2>
      <p>${parentID} · ${parent.title}</p>
      <section class="routing-load">
        <strong>Across this project’s goals</strong>
        ${hasCodex ? html`<small>${capacity(state, active)}</small>` : ""}
        ${state.agents.map(agent => {
          const open = work.get(agent.id);
          const tool = agent.provider === "codex" ? "Codex · Approval required" :
            (agent.provider === "demo" ? "Local demo" : "Claude") + " · Assignment only";
          return html`<div>
            <strong>${agent.name}</strong> · ${open.length} open <b data-load="${agent.id}"></b>
            <small>${agent.role} · ${tool}</small>
            ${open.length > 2 ? html`<details><summary>Current tickets</summary>${open.map(current)}</details>` : open.map(current)}
          </div>`;
        })}
      </section>
      <fieldset><legend>Unassigned backlog tasks with no blockers</legend>
        ${ready.map(item => html`<label>${item.id} · ${item.title}
          <select name="${item.id}">${options(labels, "")}</select></label>`)}
      </fieldset>
      <small>Only assignments are saved. Each Codex request needs a separate preview and approval and may incur charges.</small>
      <div class="form-error" role="alert" tabindex="-1" hidden></div>
      <div class="modal-actions"><span role="status"></span><button type="button" data-action="cancel">Cancel</button>
        <button type="submit" class="primary" disabled>Assign</button></div>
    </form>`;
    const form = modal.querySelector("form");
    const save = form.querySelector("[type=submit]");
    function selected() {
      return [...new FormData(form)].filter(([, id]) => id).map(([itemID, assigneeID]) => ({itemID, assigneeID}));
    }
    form.onchange = () => {
      const picks = selected();
      for (const label of form.querySelectorAll("[data-load]")) {
        const count = picks.filter(pick => pick.assigneeID === label.dataset.load).length;
        label.textContent = count ? "+ " + count + " new" : "";
      }
      form.querySelector("[role=status]").textContent = picks.length + " selected";
      save.disabled = !picks.length;
    };
    form.onchange();
    form.onsubmit = async event => {
      event.preventDefault();
      if (form.inert || save.disabled) return;
      const picks = selected();
      const expectedAgents = {};
      for (const {assigneeID} of picks) expectedAgents[assigneeID] = state.agentRevisions[assigneeID];
      form.inert = true;
      try {
        await context.post("/api/workspace/items/" + parentID + "/plan", {
          approved: true, expectedAgents, assignments: { revisions, tasks: picks },
        });
        if (!modal.open || !form.isConnected) return;
        modal.close();
        const row = view.querySelector('[data-subtask="' + picks[0].itemID + '"]');
        (row?.querySelector('[data-task="select"], [data-task="compose"]') ||
          row?.querySelector("[data-check]") || row?.querySelector("a"))?.focus();
      } catch (err) {
        if (!modal.open || !form.isConnected) return;
        form.inert = false;
        error(err.message);
        form.querySelector(".form-error").focus();
      }
    };
    modal.showModal();
    modal.scrollTop = 0;
    const first = form.querySelector("select");
    const bottom = modal.getBoundingClientRect().bottom;
    (first.getBoundingClientRect().bottom > bottom ? form.querySelector("h2") : first).focus();
  });
}
