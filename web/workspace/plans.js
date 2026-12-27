import { standalone, useTickets } from "./existing-plan.js";
import { taskIndex } from "./readiness.js";
import { html, options, statuses } from "./ui.js";

const question = /[?؟？]$/;

export function checklistLines(state, checklist) {
  const titles = [], questions = [];
  const messages = new Map(state.messages.map(m => [m.id, m.body]));
  for (const id of checklist.input.messageIDs) {
    for (const line of messages.get(id).split("\n")) {
      const text = line.trim();
      if (text) (question.test(text) ? questions : titles).push(text);
    }
  }
  return { titles, questions };
}

function latest(state, item) {
  return state.checklists?.findLast(c => c.input.item.id === item.id);
}

function current(state, item, check) {
  const matches = (before, now) => now && Object.keys(before).every(k => before[k] === now[k]);
  return check?.acceptedAt && matches(check.input.item, item) &&
    (!check.input.agent || state.agents.some(agent => matches(check.input.agent, agent)));
}

function people(state) {
  return { "": "Unassigned", me: "You",
    ...Object.fromEntries(state.agents.map(a => [a.id, a.name + " · Agent"])) };
}

function questions(lines) {
  return lines.length ? html`<details><summary>Open questions (${lines.length})</summary>
    <ul>${lines.map(line => html`<li>${line}</li>`)}</ul></details>` : "";
}

export function planPanel(state, item) {
  const plan = state.plans?.find(p => p.parentID === item.id || p.tasks.some(t => t.itemID === item.id));
  if (!plan) {
    if (item.status === "done") return "";
    const check = latest(state, item);
    const eligible = current(state, item, check);
    return html`<section class="checklist plan" data-parent="${item.id}">
      <h3>Plan subtasks</h3>
      <small>Split this ticket into linked tasks. Assignments never start an agent.</small>
      <div class="check-actions">
        ${eligible ? html`<button data-plan="checklist">From accepted checklist</button>` : ""}
        <button data-plan="blank">Start blank plan</button>
        ${standalone(state, item).length ? html`<button data-plan="existing">Use existing tickets</button>` : ""}
      </div>
      ${check?.acceptedAt && !eligible ? html`<small>The ticket or agent changed. Accept an updated checklist to use it here.</small>` : ""}
    </section>`;
  }
  const items = new Map(state.items.map(t => [t.id, t]));
  const link = id => html`<a href="#item/${id}">${id} · ${items.get(id).title}</a>`;
  const tasks = taskIndex(state);
  function readiness(task) {
    const { blockers: waiting, readiness: status } = tasks.get(task.itemID);
    if (status === "done") return "Done";
    return waiting.length ? html`Waiting on ${waiting.map(({id}, i) => html`${i ? ", " : ""}<a href="#item/${id}">${id}</a>`)}` : "Ready";
  }
  if (item.id !== plan.parentID) {
    const task = plan.tasks.find(t => t.itemID === item.id);
    return html`<section class="checklist plan"><h3>Subtask of ${link(plan.parentID)}</h3>
      <span>${readiness(task)}</span>
      ${task.dependsOn.length ? html`<details><summary>Dependencies</summary>
        <ul>${task.dependsOn.map(id => html`<li>${link(id)} · ${statuses[items.get(id).status]}</li>`)}</ul></details>` : ""}
    </section>`;
  }
  const done = plan.tasks.filter(t => items.get(t.itemID).status === "done").length;
  const labels = people(state);
  const check = state.checklists?.find(c => c.id === plan.checklistID);
  return html`<section class="checklist plan" data-parent="${item.id}">
    <h3 id="plan-title" tabindex="-1">Subtasks · ${done} of ${plan.tasks.length} done</h3>
    <div class="check-actions">
      <a href="#project/${item.projectID}/goals">View project goals</a>
      ${plan.tasks.length > 1 ? html`<button data-plan="dependencies">Edit dependencies</button>` : ""}
    </div>
    <progress aria-labelledby="plan-title" value="${done}" max="${plan.tasks.length}"></progress>
    ${plan.tasks.map(task => {
      const t = items.get(task.itemID);
      const finished = task.dependsOn.filter(id => items.get(id).status === "done");
      const reopened = t.status === "done" ? tasks.get(t.id).blockers : [];
      return html`<div class="plan-task"><strong>${link(t.id)}</strong>
        <small>${labels[t.assigneeID]} · ${statuses[t.status]}${t.status === "done" ? "" : html` · ${readiness(task)}`}</small>
        ${reopened.length ? html`<small>Recheck dependencies ·
          ${reopened.map(({id}) => html`<a href="#item/${id}">${id}</a> `)}
        </small>` : ""}
        ${finished.length ? html`<small>Finished dependencies ·
          ${finished.map(id => html`<a href="#item/${id}">${id}</a> `)}
        </small>` : ""}
      </div>`;
    })}
    ${check ? questions(checklistLines(state, check).questions) : ""}
  </section>`;
}

export function planError(rows) {
  if (!rows.length || rows.length > 20) return "Keep 1 to 20 tasks in this plan.";
  const titles = new Set();
  for (const [i, row] of rows.entries()) {
    const title = row.title.trim();
    if (!title || [...title].length > 200) return `Give task ${i + 1} a title of 1 to 200 characters.`;
    if (question.test(title)) return `Task ${i + 1} is a question. Keep questions separate.`;
    if (titles.has(title.toLowerCase())) return `Give task ${i + 1} a different title.`;
    titles.add(title.toLowerCase());
  }
  return cycleError(rows);
}

function cycleError(rows) {
  const visiting = new Set(), done = new Set();
  function cycle(i) {
    if (done.has(i)) return false;
    if (visiting.has(i)) return true;
    visiting.add(i);
    if (rows[i].dependsOn.some(cycle)) return true;
    visiting.delete(i);
    done.add(i);
    return false;
  }
  const index = rows.findIndex((_, i) => cycle(i));
  return index < 0 ? "" : `Remove the dependency cycle involving task ${index + 1}.`;
}

export function removeTask(rows, index) {
  rows.splice(index, 1);
  for (const row of rows) {
    row.dependsOn = row.dependsOn.filter(i => i !== index).map(i => i > index ? i - 1 : i);
  }
}

function editor(item, labels, rows, openQuestions) {
  return html`<form class="check-form plan-editor">
    <h2 id="dialog-title">Plan subtasks for ${item.id}</h2>
    <p>${item.title}</p>
    <small>Create up to 20 backlog tickets together. You can change assignments and dependencies later. No agent will run.</small>
    ${questions(openQuestions)}
    ${rows.map((row, i) => html`<fieldset data-row="${i}">
      <legend>Task ${i + 1}</legend>
      <label>Title<input name="title" value="${row.title}" required></label>
      <label>Assigned to<select name="assignee">${options(labels, row.assigneeID)}</select></label>
      ${rows.length > 1 ? html`<details><summary>Depends on (<span>${row.dependsOn.length}</span>)</summary>
        ${rows.map((other, j) => j === i ? "" : html`<label class="check-option">
          <input type="checkbox" value="${j}" ${row.dependsOn.includes(j) ? "checked" : ""}>
          <span>${j + 1}. <span data-name="${j}">${other.title}</span></span></label>`)}
      </details><button type="button" data-remove="${i}" aria-label="Remove task ${i + 1}">Remove</button>` : ""}
    </fieldset>`)}
    ${rows.length < 20 ? html`<button type="button" data-add>Add task</button>` : ""}
    <div class="form-error" role="alert" tabindex="-1" hidden></div>
    <div class="modal-actions"><button type="button" data-action="cancel">Cancel</button>
      <button type="submit" class="primary">Create subtasks (${rows.length})</button></div>
  </form>`;
}

function editDependencies({ view, modal, context, error }, item) {
  const { state } = context;
  const plan = state.plans.find(p => p.parentID === item.id);
  const revision = state.planRevisions[item.id];
  const labels = people(state);
  const items = new Map(state.items.map(t => [t.id, t]));
  const tasks = plan.tasks.map(t => items.get(t.itemID));
  const label = t => html`${t.id} · ${t.title} <small>${labels[t.assigneeID]} · ${statuses[t.status]}</small>`;
  modal.innerHTML = html`<form class="check-form plan-editor">
    <h2 id="dialog-title">Edit dependencies</h2>
    <p>${item.id} · ${item.title}</p>
    <small>Choose which tasks must finish first. Saving updates readiness only. It won’t change ticket statuses or start work.</small>
    ${tasks.map((t, i) => html`<fieldset data-row="${i}">
      <legend>${i + 1}. ${label(t)}</legend>
      <details><summary>Depends on <span></span></summary>
        ${tasks.map((other,j) => i === j ? "" : html`<label class="check-option">
          <input type="checkbox" value="${j}" ${plan.tasks[i].dependsOn.includes(other.id) ? "checked" : ""}>
          <span>${label(other)}</span></label>`)}
      </details>
    </fieldset>`)}
    <div data-changes aria-live="polite"></div>
    <div class="form-error" role="alert" tabindex="-1" hidden></div>
    <div class="modal-actions"><button type="button" data-action="cancel">Cancel</button>
      <button type="submit" class="primary">Save dependencies</button></div>
  </form>`;
  const form = modal.querySelector("form");
  const save = form.querySelector("[type=submit]");
  function read() {
    const changes = [];
    const rows = Array.from(form.querySelectorAll("fieldset"), (field, i) => {
      const dependsOn = Array.from(field.querySelectorAll("input:checked"), box => Number(box.value));
      const ids = dependsOn.map(j => tasks[j].id);
      const before = plan.tasks[i].dependsOn;
      const list = ids => ids.join(", ") || "none";
      field.querySelector("summary span").textContent = list(ids);
      if (ids.length !== before.length || ids.some(id => !before.includes(id))) {
        changes.push(html`<small>${tasks[i].id} · ${list(before)} → ${list(ids)}</small>`);
      }
      return {dependsOn};
    });
    form.querySelector("[data-changes]").innerHTML = html`${changes}`;
    const invalid = cycleError(rows);
    error(invalid);
    save.disabled = !changes.length || Boolean(invalid);
    return rows;
  }
  modal.showModal();
  form.querySelector("summary").focus();
  form.onchange = read;
  read();
  form.onsubmit = async event => {
    event.preventDefault();
    if (form.inert || save.disabled) return;
    const rows = read();
    if (save.disabled) return;
    form.inert = true;
    try {
      const links = rows.map(({dependsOn}, i) => ({
        itemID: tasks[i].id, dependsOn: dependsOn.map(j => tasks[j].id),
      }));
      await context.post("/api/workspace/items/" + item.id + "/plan", {
        approved: true, dependencies: {revision, tasks: links},
      });
      modal.close();
      view.querySelector("#plan-title")?.focus();
    } catch (err) {
      form.inert = false;
      error(err.message);
      form.querySelector(".form-error").focus();
    }
  };
}

export function setupPlans({ view, modal, context, error }) {
  view.addEventListener("click", event => {
    const button = event.target.closest("[data-plan]");
    if (!button) return;
    const { state } = context;
    const item = state.items.find(t => t.id === button.closest("[data-parent]").dataset.parent);
    if (button.dataset.plan === "existing") return useTickets({ view, modal, context, error }, item, people(state));
    if (button.dataset.plan === "dependencies") return editDependencies({ view, modal, context, error }, item);
    const check = button.dataset.plan === "checklist" ? latest(state, item) : null;
    const lines = check ? checklistLines(state, check) : {titles: [], questions: []};
    if (lines.titles.length > 20) {
      error("This checklist has over 20 tasks. Revise it with fewer lines or start a blank plan.");
      return;
    }
    const row = title => ({title, assigneeID: "", dependsOn: []});
    const rows = lines.titles.length ? lines.titles.map(row) : [row("")];
    const labels = people(state);

    function draw(focus) {
      modal.innerHTML = editor(item, labels, rows, lines.questions);
      const form = modal.querySelector("form");
      if (!modal.open) modal.showModal();
      form.querySelectorAll("[name=title]")[focus].focus();
      let invalid = false;
      form.oninput = event => {
        const field = event.target;
        const group = field.closest("fieldset");
        const entry = rows[group.dataset.row];
        if (field.name === "title") {
          entry.title = field.value;
          form.querySelectorAll(`[data-name="${group.dataset.row}"]`).forEach(el => el.textContent = entry.title);
        } else if (field.name === "assignee") {
          entry.assigneeID = field.value;
        } else {
          entry.dependsOn = Array.from(group.querySelectorAll("input:checked"), box => Number(box.value));
          group.querySelector("summary span").textContent = entry.dependsOn.length;
        }
        if (invalid) error(planError(rows));
      };
      form.onclick = event => {
        if (event.target.hasAttribute("data-add")) {
          rows.push(row(""));
          draw(rows.length - 1);
        } else if (event.target.hasAttribute("data-remove")) {
          const index = Number(event.target.dataset.remove);
          removeTask(rows, index);
          draw(Math.min(index, rows.length - 1));
        }
      };
      form.onsubmit = async event => {
        event.preventDefault();
        if (form.inert) return;
        form.inert = true;
        try {
          const message = planError(rows);
          invalid = Boolean(message);
          if (message) throw new Error(message);
          const expectedAgents = {};
          for (const { assigneeID } of rows) {
            if (assigneeID && assigneeID !== "me") expectedAgents[assigneeID] = state.agentRevisions[assigneeID];
          }
          await context.post("/api/workspace/items/" + item.id + "/plan", {
            approved: true, expectedItem: item, expectedAgents, checklistID: check?.id || "",
            tasks: rows.map(t => ({...t, title: t.title.trim()})),
          });
          modal.close();
          view.querySelector("#plan-title")?.focus();
        } catch (err) {
          form.inert = false;
          error(err.message);
          form.querySelector(".form-error").focus();
        }
      };
    }
    draw(0);
  });
}
