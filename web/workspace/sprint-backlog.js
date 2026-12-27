import { estimate, totals } from "./estimates.js";
import { html, statuses } from "./ui.js";

const clock = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

function ticketList(ids, titles, review = false) {
  return html`<ul ${review ? "tabindex=0" : ""}>${ids.map(id => html`<li>${id} · ${titles.get(id)}</li>`)}</ul>`;
}

export function scopeHistory(sprint, items) {
  if (!sprint.scopeChanges?.length) return "";
  const titles = new Map(items.map(t => [t.id, t.title]));
  return html`<div class="scope-log">
    <strong>Scope changes · ${sprint.initialScope.length} at start → ${sprint.tickets.length} ${sprint.state === "completed" ? "at completion" : "now"}</strong>
    <ol tabindex="0" aria-label="Scope changes">${sprint.scopeChanges.slice().reverse().map(change => html`<li>
      <time datetime="${change.at}">${clock.format(new Date(change.at))}</time>
      ${change.added?.length ? html`<strong>Added</strong>${ticketList(change.added, titles)}` : ""}
      ${change.removed?.length ? html`<strong>Removed</strong>${ticketList(change.removed, titles)}` : ""}
    </li>`)}</ol>
  </div>`;
}

export function backlogCounts(current, items) {
  const ids = new Set(current?.tickets);
  const open = items.filter(t => t.status !== "done");
  const scoped = open.filter(t => ids.has(t.id)).length;
  return html`<small class="scope-count">${current ? scoped + " remaining · " : ""}${open.length - scoped} unplanned</small>`;
}

// Group tickets by the reviewed snapshot. Toggling a checkbox never moves it
// out from under the keyboard or loses a selection hidden by search.
export function openBacklog({ modal, current, items, save, error, blocked }) {
  const original = new Set(current.tickets);
  const selected = new Set(original);
  const titles = new Map(items.map(t => [t.id, t.title]));
  const open = items.filter(t => t.status !== "done");
  const scoped = open.filter(t => original.has(t.id));
  const unplanned = open.filter(t => !original.has(t.id));
  const finished = original.size - scoped.length;
  function group(label, tickets, empty) {
    return html`<fieldset><legend>${label} (${tickets.length})</legend>
      ${tickets.length ? tickets.map(t => html`<label class="check-option">
        <input type="checkbox" name="scope" value="${t.id}" ${original.has(t.id) ? "checked" : ""}>
        <span>${t.id} · ${t.title}<small>${statuses[t.status]} · ${estimate(t.storyPoints)}</small></span>
      </label>`) : html`<small>${empty}</small>`}
    </fieldset>`;
  }
  modal.innerHTML = html`<form class="check-form sprint-form backlog">
    <h2 id="dialog-title">Sprint backlog · ${current.name}</h2>
    <div class="scope-picker">
      ${open.length ? html`<p>Check tickets to add them. Uncheck to return them to unplanned work. ${finished ? "Done tickets stay in place (" + finished + ")." : ""}</p>
        <label>Find open tickets<input type="search" autocomplete="off" placeholder="Ticket ID or title"></label>
        <div class="scope-options">
          ${group("In sprint", scoped, "No remaining work in this sprint.")}
          ${group("Unplanned", unplanned, "All open tickets are in this sprint.")}
          <small hidden data-empty>No matching open tickets. Try another ID or title.</small>
        </div>` : html`<strong>No open tickets in this project.</strong>`}
      <div role="status"><small data-total></small><strong data-estimate></strong></div>
    </div>
    <div class="scope-preview" hidden></div>
    <div role="alert" class="form-error" hidden></div>
    <div class="modal-actions">
      <button type="button" data-action="cancel">Cancel</button>
      <button type="button" data-back hidden>Back</button>
      <button type="submit" class="primary" disabled>Review changes</button>
    </div>
  </form>`;
  const form = modal.querySelector("form");
  const picker = form.querySelector(".scope-picker");
  const preview = form.querySelector(".scope-preview");
  const search = picker.querySelector("input[type=search]");
  const submit = form.querySelector("[type=submit]");
  const back = form.querySelector("[data-back]");
  const cancel = form.querySelector("[data-action=cancel]");
  const choices = [...picker.querySelectorAll("[name=scope]")];
  const total = picker.querySelector("[data-total]");
  const additions = () => [...selected].filter(id => !original.has(id));
  const removals = () => [...original].filter(id => !selected.has(id));
  function refresh() {
    const query = search?.value.trim().toLowerCase();
    let shown = 0;
    for (const box of choices) {
      const match = !query || (box.value + " " + titles.get(box.value)).toLowerCase().includes(query);
      box.closest("label").hidden = !match;
      if (match) shown++;
    }
    if (search) {
      picker.querySelector("[data-empty]").hidden = !!shown;
      for (const group of picker.querySelectorAll("fieldset")) {
        group.hidden = !!query && !group.querySelector("label:not([hidden])");
      }
    }
    const added = additions().length, removed = removals().length;
    total.textContent = selected.size ? shown + " shown · " + added + " to add · " + removed + " to remove" : "Keep at least one ticket in the sprint.";
    picker.querySelector("[data-estimate]").textContent = "Selected · " + totals(items, selected);
    submit.disabled = !selected.size || !(added || removed);
  }
  picker.oninput = event => {
    const input = event.target;
    if (input.name === "scope") {
      if (input.checked) selected.add(input.value);
      else selected.delete(input.value);
    }
    refresh();
  };
  if (search) search.onkeydown = event => {
    if (event.key !== "Enter" || event.isComposing) return;
    event.preventDefault();
    choices.find(box => !box.closest("label").hidden)?.focus();
  };
  back.onclick = () => {
    error();
    preview.hidden = back.hidden = true;
    picker.hidden = false;
    submit.textContent = "Review changes";
    search.focus();
  };
  form.onsubmit = async event => {
    event.preventDefault();
    if (blocked() || submit.disabled) return;
    if (preview.hidden) {
      const added = additions(), removed = removals();
      preview.innerHTML = html`<strong>Tickets in sprint · ${original.size} → ${selected.size}</strong>
        <div>Current · ${totals(items, original)}<br>Proposed · ${totals(items, selected)}</div>
        ${added.length ? html`<h3>Add to sprint</h3>${ticketList(added, titles, true)}` : ""}
        ${removed.length ? html`<h3>Return to unplanned</h3>${ticketList(removed, titles, true)}` : ""}
        <small>Ticket statuses and assignments stay unchanged.</small>`;
      picker.hidden = true;
      preview.hidden = back.hidden = false;
      submit.textContent = "Apply changes";
      back.focus();
      modal.scrollTop = 0;
      return;
    }
    back.disabled = cancel.disabled = submit.disabled = true;
    try {
      await save([...selected]);
      if (form.isConnected && modal.open) {
        modal.close();
        document.querySelector("[data-sprint=scope]")?.focus();
        document.querySelector("#notice").textContent = "Sprint scope updated.";
      }
    } catch (err) {
      if (!form.isConnected || !modal.open) return;
      error(err.message);
      back.disabled = cancel.disabled = submit.disabled = false;
      back.focus();
    }
  };
  refresh();
  modal.showModal();
  (search || cancel).focus();
}
