import { html, priorities, statuses } from "./ui.js";

export function standalone(state, parent) {
  return state.items.filter(t => t.projectID === parent.projectID && t.id !== parent.id &&
    state.standaloneRevisions?.[t.id]);
}

export function useTickets({ view, modal, context, error }, parent, names) {
  const { state } = context;
  const revisions = state.standaloneRevisions;
  const tickets = standalone(state, parent).reverse();
  const selected = new Set();
  const label = t => html`<span>${t.id} · ${t.title}<small>${names[t.assigneeID]} · ${statuses[t.status]} · ${priorities[t.priority]} priority</small></span>`;
  modal.innerHTML = html`<form class="check-form plan-editor">
    <h2 id="dialog-title" tabindex="-1">Use existing tickets</h2>
    <p>${parent.id} · ${parent.title}</p>
    <section data-picker>
      <small>Choose up to 20 tickets from this project. Tickets in other plans are excluded, even after completion.</small>
      <label>Find by title or ID<input type="search" autocomplete="off"></label>
      <fieldset data-candidates><legend>Available tickets</legend></fieldset>
      <small data-count role="status"></small>
    </section>
    <section data-selection hidden>
      <p>These tickets will become subtasks of ${parent.id}. They keep their status, assignee, priority and original conversation.</p>
      <ul></ul>
      <small>You can edit dependencies later. You can’t change plan membership after saving. No agent will run.</small>
    </section>
    <div class="form-error" role="alert" tabindex="-1" hidden></div>
    <div class="modal-actions">
      <button type="button" data-action="cancel">Cancel</button>
      <button type="button" data-back hidden>Change selection</button>
      <button type="submit" class="primary">Review selection</button>
    </div>
  </form>`;
  const form = modal.querySelector("form");
  const search = form.querySelector("[type=search]");
  const candidates = form.querySelector("[data-candidates]");
  const picker = form.querySelector("[data-picker]");
  const review = form.querySelector("[data-selection]");
  const submit = form.querySelector("[type=submit]");
  const back = form.querySelector("[data-back]");
  const title = form.querySelector("h2");
  const rows = tickets.map(t => {
    const row = document.createElement("label");
    row.className = "check-option";
    row.innerHTML = html`<input type="checkbox" value="${t.id}">${label(t)}`;
    candidates.append(row);
    return {row, box: row.querySelector("input"), text: (t.id + " " + t.title).toLowerCase()};
  });
  function update() {
    const query = search.value.trim().toLowerCase();
    let matches = 0;
    for (const {row, box, text} of rows) {
      row.hidden = !text.includes(query);
      if (!row.hidden) matches++;
      box.disabled = selected.size >= 20 && !box.checked;
    }
    submit.disabled = !selected.size;
    form.querySelector("[data-count]").textContent = `${matches} shown · ${selected.size} of 20 selected`;
  }
  search.oninput = update;
  candidates.onchange = ({target}) => {
    if (target.checked) selected.add(target.value);
    else selected.delete(target.value);
    update();
  };
  back.onclick = () => {
    review.hidden = back.hidden = true;
    picker.hidden = false;
    title.textContent = "Use existing tickets";
    submit.textContent = "Review selection";
    error();
    search.focus();
  };
  form.onsubmit = async event => {
    event.preventDefault();
    if (form.inert || !selected.size || selected.size > 20) return;
    const chosen = tickets.filter(t => selected.has(t.id));
    if (review.hidden) {
      picker.hidden = true;
      review.hidden = back.hidden = false;
      review.querySelector("ul").innerHTML = html`${chosen.map(t => html`<li>${label(t)}</li>`)}`;
      title.textContent = "Review selected tickets";
      submit.textContent = `Link tickets (${chosen.length})`;
      title.focus();
      return;
    }
    form.inert = true;
    try {
      await context.post("/api/workspace/items/" + parent.id + "/plan", {
        approved: true,
        existing: {revision: revisions[parent.id], tickets: chosen.map(t => ({id:t.id, revision:revisions[t.id]}))},
      });
      modal.close();
      view.querySelector("#plan-title")?.focus();
    } catch (err) {
      form.inert = false;
      error(err.message);
      form.querySelector(".form-error").focus();
    }
  };
  update();
  modal.showModal();
  search.focus();
}
