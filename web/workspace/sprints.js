import { estimate, totals } from "./estimates.js";
import { backlogCounts, openBacklog, scopeHistory } from "./sprint-backlog.js";
import { html, statuses } from "./ui.js";

function members(sprint, items) {
  const ids = new Set(sprint.tickets);
  return items.filter(t => ids.has(t.id));
}

function rows(tickets, unfinished, showPoints = true) {
  return html`<ul class="sprint-rows">${tickets.map(t => html`<li>
    <a href="#item/${t.id}">${t.id} · ${t.title}</a>
    <span>${unfinished ? (unfinished.has(t.id) ? "Unfinished" : "Done") : statuses[t.status]}${showPoints ? html`<small>${estimate(t.storyPoints)}</small>` : ""}</span>
  </li>`)}</ul>`;
}

const labels = { scope: "Backlog", create: "Plan sprint", edit: "Edit sprint", start: "Start sprint", complete: "Complete sprint", history: "Sprint history" };

function action(kind) {
  return html`<button type="button" data-sprint="${kind}" aria-haspopup="dialog">${labels[kind]}</button>`;
}

export function sprintPanel(state, project, items) {
  if (state.reviewAvailable) return "";
  const plans = state.sprints?.filter(s => s.projectID === project) || [];
  const current = plans.find(s => s.state !== "completed");
  const history = plans.some(s => s.state === "completed") ? action("history") : "";
  if (!current) return html`<div class="sprint-actions sprint-new">${action("create")}${backlogCounts(current, items)}${history}</div>`;
  const selected = members(current, items);
  const done = selected.filter(t => t.status === "done").length;
  const active = current.state === "active";
  const changes = current.scopeChanges?.length;
  return html`<section class="sprint" aria-labelledby="sprint-heading">
    <div class="sprint-heading">
      <h2 id="sprint-heading"><span>${active ? "Active" : "Planned"}</span> ${current.name}</h2>
      ${current.target ? html`<time datetime="${current.target}">Target ${current.target}</time>` : ""}
    </div>
    <p>${current.goal}</p>
    <div class="sprint-estimates">${totals(selected)}</div>
    <progress aria-label="Sprint tickets completed" value="${done}" max="${selected.length || 1}"></progress>
    <details>
      <summary>${done} of ${selected.length} done · Sprint tickets${changes ? " · " + changes + (changes === 1 ? " scope change" : " scope changes") : ""}</summary>
      ${selected.length ? rows(selected) : "Edit the sprint to add project tickets."}
      ${scopeHistory(current, items)}
    </details>
    ${backlogCounts(current, items)}
    <div class="sprint-actions">${active ? action("scope") : ""}${action("edit")}${selected.length ? action(active ? "complete" : "start") :
      html`<small>Add tickets to start.</small>`}${history}</div>
  </section>`;
}

function fields(sprint) {
  return html`<label>Sprint name<input name="name" required maxlength="80" value="${sprint?.name}" autocomplete="off"></label>
    <label>Goal<input name="goal" required maxlength="400" value="${sprint?.goal}" autocomplete="off"></label>
    <label>Target date (optional)<input type="date" name="target" value="${sprint?.target}" max="9999-12-31"></label>`;
}

function editor(current, items) {
  if (current?.state === "active") return html`${fields(current)}<small>Use Backlog to change the remaining tickets.</small>`;
  const selected = new Set(current?.tickets);
  return html`${fields(current)}
    <fieldset><legend>Project tickets · <span role="status" id="sprint-count"><span>${selected.size} selected</span><small>${totals(items, selected)}</small></span></legend>
    ${items.length ? html`<div class="sprint-pick">${items.map(t => html`<label class="check-option">
      <input type="checkbox" name="tickets" value="${t.id}" ${selected.has(t.id) ? "checked" : ""}>
      <span>${t.id} · ${t.title}<small>${statuses[t.status]} · ${estimate(t.storyPoints)}</small></span>
    </label>`)}</div>` : html`<small>Create tickets in this project and add them later.</small>`}
    </fieldset><small>Removing a ticket from the sprint keeps it in the project.</small>`;
}

function review(current, items, completing) {
  const selected = members(current, items);
  const unfinished = selected.filter(t => t.status !== "done");
  return html`<p>${current.name} · ${current.goal}</p>
    <strong>${selected.length - unfinished.length} of ${selected.length} done</strong>
    <small>${totals(selected)}</small>
    ${rows(selected)}
    ${completing && unfinished.length ? html`<fieldset><legend>${unfinished.length} unfinished</legend>
      <label class="check-option"><input type="radio" name="handling" value="release" required>Leave outside a sprint</label>
      <label class="check-option"><input type="radio" name="handling" value="carry">Move to a new planned sprint</label>
    </fieldset><fieldset hidden disabled data-next-sprint><legend>Next sprint</legend>${fields()}</fieldset>` : ""}
    <small>${completing ? "Completion saves this result in sprint history." : "You can still edit the sprint after it starts."} Ticket statuses stay unchanged.</small>`;
}

function history(plans, items) {
  return plans.filter(s => s.state === "completed").reverse().map(s => {
    const unfinished = new Set(s.unfinished);
    const snapshot = members(s, items).map(t => ({ ...t, storyPoints: s.estimates?.[t.id] }));
    const next = plans.find(p => p.id === s.carryTo);
    return html`<section><h3>${s.name}</h3><div>${s.goal}</div>
      <small>${s.target ? "Target " + s.target + " · " : ""}${s.tickets.length - unfinished.size} of ${s.tickets.length} done at completion</small>
      ${unfinished.size ? html`<small>${unfinished.size} unfinished · ${next ? "Moved to " + next.name : "Left outside a sprint"}</small>` : ""}
      <small>${s.estimates ? totals(snapshot) : "Estimates were not recorded for this sprint."}</small>
      ${rows(snapshot, unfinished, !!s.estimates)}${scopeHistory(s, items)}</section>`;
  });
}

export function setupSprints({ view, modal, context, error, blocked }) {
  view.addEventListener("click", event => {
    const trigger = event.target.closest("[data-sprint]");
    if (!trigger || blocked() || context.state.reviewAvailable) return;
    const project = trigger.closest(".tickets").dataset.project;
    const state = context.state;
    const revision = state.sprintRevisions[project];
    const plans = state.sprints?.filter(s => s.projectID === project) || [];
    const current = plans.find(s => s.state !== "completed");
    const items = state.items.filter(t => t.projectID === project);
    const kind = trigger.dataset.sprint;
    const path = "/api/workspace/projects/" + project + "/sprints";
    if (kind === "scope") {
      return openBacklog({ modal, current, items, error, blocked,
        save: tickets => context.post(path, { action: kind, revision, tickets, approved: true }) });
    }
    const editing = kind === "create" || kind === "edit";
    const reading = kind === "history";
    const completing = kind === "complete";
    modal.innerHTML = html`<form class="check-form sprint-form">
      <h2 id="dialog-title">${labels[kind]}</h2>
      ${reading ? history(plans, items) : editing ? editor(current, items) : review(current, items, completing)}
      <div role="alert" class="form-error" hidden></div>
      <div class="modal-actions">
        <button type="button" data-action="cancel">${reading ? "Close" : "Cancel"}</button>
        ${reading ? "" : html`<button class="primary" type="submit">${editing ? "Save sprint" : labels[kind]}</button>`}
      </div>
    </form>`;
    const form = modal.querySelector("form");
    const cancel = form.querySelector("[data-action=cancel]");
    modal.showModal();
    (editing ? form.querySelector("input") : cancel).focus();
    if (reading) return;
    const next = form.querySelector("[data-next-sprint]");
    form.onchange = () => {
      if (editing && current?.state !== "active") {
        const selected = new Set(new FormData(form).getAll("tickets"));
        form.querySelector("#sprint-count span").textContent = selected.size + " selected";
        form.querySelector("#sprint-count small").textContent = totals(items, selected);
      }
      if (next) next.disabled = next.hidden = form.elements.handling.value !== "carry";
    };
    form.onsubmit = async event => {
      event.preventDefault();
      if (blocked()) return;
      const data = new FormData(form);
      const payload = { action: kind, revision };
      if (editing || data.get("handling") === "carry") {
        for (const key of ["name", "goal", "target"]) payload[key] = data.get(key);
      }
      if (editing) payload.tickets = current?.state === "active" ? current.tickets : data.getAll("tickets");
      if (completing) Object.assign(payload, { approved: true, handling: data.get("handling") || "" });
      const controls = [...form.elements].filter(el => !el.disabled);
      controls.forEach(el => el.disabled = true);
      try {
        await context.post(path, payload);
        if (!modal.open || !form.isConnected) return;
        modal.close();
        view.querySelector("[data-sprint]")?.focus();
        document.querySelector("#notice").textContent = completing ? "Sprint completed." : kind === "start" ? "Sprint started." : "Sprint saved.";
      } catch (err) {
        if (!modal.open || !form.isConnected) return;
        controls.forEach(el => el.disabled = false);
        error(err.message);
        cancel.focus();
      }
    };
  });
}
