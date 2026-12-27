import { html, statuses, priorities } from "./ui.js";

export const dependencies = { blocking: "Blocking others", dependent: "Has dependencies", independent: "No dependencies" };

export function goalLabels(state, project) {
  if (!state.plans?.length) return {};
  const parents = new Set(state.plans.map(plan => plan.parentID));
  return Object.fromEntries(state.items.filter(t => t.projectID === project && parents.has(t.id))
    .map(t => [t.id, t.id + " · " + t.title]));
}

function describe(state, saved, goals) {
  const { assignee, status, priority, readiness, query, goal, dependency } = saved.filters;
  const assigned = assignee === "me" ? state.user.name : assignee === "unassigned" ? "Unassigned" :
    state.agents.find(agent => agent.id === assignee)?.name;
  return [saved.layout === "board" ? "Board" : "List", goal && "Goal " + goals[goal], assigned,
    statuses[status], priorities[priority], dependencies[dependency],
    readiness === "ready" ? "Ready" : readiness === "waiting" ? "Waiting" : "",
    query && "“" + query + "”"].filter(Boolean).join(" · ");
}

function projectViews(state, project) {
  return state.ticketViews?.filter(v => v.projectID === project) || [];
}

export function viewControls(state, project) {
  if (state.reviewAvailable) return "";
  const count = projectViews(state, project).length;
  return html`<span class="saved-views">
    ${count ? html`<button type="button" data-views="open" aria-haspopup="dialog">Saved views (${count})</button>` : ""}
    <button type="button" data-views="create" aria-haspopup="dialog">Save view…</button>
  </span>`;
}

export function setupProjectViews({ view, modal, context, filters, request, render, navigate, error }) {
  view.addEventListener("click", event => {
    const trigger = event.target.closest("[data-views]");
    if (!trigger || context.state.reviewAvailable) return;
    const { project, layout } = trigger.closest(".tickets").dataset;
    const path = "/api/workspace/projects/" + project + "/views";
    const current = { layout, filters: filters.get(project) || {} };
    const rows = projectViews(context.state, project);
    const goals = goalLabels(context.state, project);
    const projectName = context.state.projects.find(p => p.id === project).name;
    const title = { create: "Save view", rename: "Rename view", delete: "Delete view" };
    const show = () => { if (!modal.open) modal.showModal(); };

    function finish() {
      modal.close();
      // Rendering replaces the opener. After the last deletion only Save remains.
      view.querySelector("[data-views]")?.focus();
    }

    function list(selected) {
      modal.innerHTML = html`<form class="check-form view-dialog">
        <h2 id="dialog-title">Saved views · ${projectName}</h2>
        <p>Open a view to replace this tab’s filters and layout. Save a new view to keep any changes.</p>
        ${rows.map(row => html`<section>
          <button type="button" data-open-view="${row.id}" aria-describedby="summary-${row.id}">${row.name}</button>
          <small id="summary-${row.id}">${describe(context.state, row, goals)}</small>
          <div class="check-actions">
            <button type="button" data-edit-view="rename" data-id="${row.id}" aria-label="Rename ${row.name}">Rename</button>
            <button type="button" data-edit-view="delete" data-id="${row.id}" aria-label="Delete ${row.name}">Delete</button>
          </div>
        </section>`)}
        <div role="alert" class="form-error" hidden></div>
        <div class="modal-actions"><button type="button" data-action="cancel">Close</button></div>
      </form>`;
      const form = modal.querySelector("form");
      form.onclick = async event => {
        const { openView, editView, id } = event.target.dataset;
        const row = rows.find(v => v.id === (openView || id));
        if (!row) return;
        if (editView) return edit(editView, row);
        const buttons = form.querySelectorAll("button");
        buttons.forEach(button => button.disabled = true);
        try {
          await request("/api/workspace");
          if (!modal.open || !form.isConnected) return;
          const saved = projectViews(context.state, project).find(v => v.id === row.id);
          if (saved?.name !== row.name) {
            // The dialog paused live updates. Reconcile the controls with the
            // fresh snapshot without applying a replaced or renamed preset.
            render();
            finish();
            error("This saved view changed in another window. Your filters and layout are unchanged.");
            return;
          }
          filters.set(project, saved.filters);
          navigate("#project/" + project + "/" + saved.layout);
          view.querySelector("#ticket-search, [data-views]")?.focus();
          document.querySelector("#notice").textContent = "Opened " + saved.name + ".";
        } catch (err) {
          if (!modal.open || !form.isConnected) return;
          buttons.forEach(button => button.disabled = false);
          error(err.message);
          event.target.focus();
        }
      };
      show();
      form.querySelector(selected ? '[data-open-view="' + selected + '"]' : "[data-open-view]").focus();
    }

    function edit(action, saved) {
      const deleting = action === "delete";
      modal.innerHTML = html`<form class="check-form view-dialog">
        <h2 id="dialog-title">${title[action]} · ${projectName}</h2>
        <p id="view-summary">${describe(context.state, saved || current, goals)}</p>
        ${deleting ? html`<strong>Delete “${saved.name}” from this project?</strong>
          <small>This removes the saved view for every window. Tickets and current filters stay unchanged.</small>` :
          html`<label>View name<input name="name" value="${saved?.name || ""}" required maxlength="60" autocomplete="off"
            aria-describedby="${saved ? "view-summary" : "view-summary view-disclosure"}"></label>
          ${!saved ? html`<small id="view-disclosure">This saves the layout, filters and search text in the local workspace. Anyone with access to the workspace or its backups can read them.</small>` : ""}`}
        <div role="alert" class="form-error" hidden></div>
        <div class="modal-actions">
          ${saved ? html`<button type="button" data-view-back>Back</button>` : html`<button type="button" data-action="cancel">Cancel</button>`}
          <button type="submit" class="${deleting ? "delete-view" : "primary"}">${title[action]}</button>
        </div>
      </form>`;
      const form = modal.querySelector("form");
      const back = form.querySelector("[data-view-back]");
      if (back) back.onclick = () => list(saved.id);
      form.onsubmit = async event => {
        event.preventDefault();
        const submit = form.querySelector("[type=submit]");
        if (submit.disabled) return;
        const record = saved ? { id: saved.id, expectedName: saved.name } : current;
        const change = deleting ? { approved: true } : { name: form.elements.namedItem("name").value.trim() };
        const controls = [...form.elements];
        controls.forEach(el => el.disabled = true);
        try {
          await context.post(path, { action, ...record, ...change });
          if (!modal.open || !form.isConnected) return;
          finish();
          document.querySelector("#notice").textContent = deleting ? "View deleted." : saved ? "View renamed." : "View saved.";
        } catch (err) {
          if (!modal.open || !form.isConnected) return;
          controls.forEach(el => el.disabled = false);
          error(err.message);
          (form.querySelector("input") || back).focus();
        }
      };
      show();
      if (deleting) back.focus();
      else form.querySelector("input").select();
    }
    if (trigger.dataset.views === "open") list();
    else edit("create");
  });
}
