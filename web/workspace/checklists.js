import { html, icon } from "./ui.js";

function versionLabel(entry) {
  if (entry.replyID) return "Shared in thread";
  if (entry.acceptedAt) return "Accepted";
  return "Ready to review";
}

export function checklistPanel(state, item, source) {
  const versions = (state.checklists ?? []).filter(c => c.input.item.id === item.id);
  const current = versions.at(-1);
  const thread = source.parentID || source.id;
  return html`<section class="checklist" aria-labelledby="check-title" data-ticket="${item.id}">
    <header>
      <span class="check-icon">${icon("list")}</span>
      <div><h3 id="check-title" tabindex="-1">Local checklist</h3>
      <small>${current ? "Version " + versions.length + " · " + versionLabel(current) : "Offline · No model or charges"}</small></div>
    </header>
    ${current ? html`<div class="check-text">${current.text}</div>
      ${versions.length > 1 ? html`<details><summary>Earlier versions (${versions.length - 1})</summary>
        ${versions.slice(0, -1).map((c, i) => html`<h4>Version ${i + 1} · ${versionLabel(c)}</h4>
          <div class="check-text">${c.text}</div>`)}
      </details>` : ""}
      <div class="check-actions">
        ${current.replyID ? html`<a class="back" href="#thread/${thread}">View in thread ${icon("arrow")}</a>` :
          current.acceptedAt ? html`<button class="primary" data-check="share">Share in original thread</button>` :
          html`<button class="primary" data-check="accept">Accept checklist</button>`}
        <button data-check="select">${current.acceptedAt ? "New version" : "Revise"}</button>
      </div>
      <small>${current.replyID ? "Shared by you. Your ticket and assignment are unchanged." :
        current.acceptedAt ? "Sharing posts the full checklist as a reply from you with a link to this ticket." :
        "Acceptance saves this version privately. Sharing is a separate step."}</small>` :
      html`<p>Turn selected thread messages into tasks and open questions. No agent runs.</p>
        <button data-check="select">Choose messages ${icon("arrow")}</button>`}
  </section>`;
}

function form(title, body, submit) {
  return html`<form class="check-form">
    <h2 id="dialog-title" tabindex="-1">${title}</h2>
    ${body}
    <div class="form-error" role="alert" hidden></div>
    <div class="modal-actions"><button type="button" data-action="cancel">Cancel</button>
      <button type="submit" class="primary">${submit}</button></div>
  </form>`;
}

function choose(state, item, previous) {
  const source = state.messages.find(m => m.id === item.messageID);
  const root = source.parentID || source.id;
  const messages = state.messages.filter(m => (m.parentID || m.id) === root);
  const selected = previous?.input.messageIDs || [];
  return form(previous ? "Revise checklist" : "Choose messages", html`
    <p>Each selected line becomes a task. Lines ending in a question mark go under open questions.</p>
    <fieldset><legend>Original thread</legend>
      ${messages.map(m => html`<label class="check-option">
        <input type="checkbox" name="message" value="${m.id}" ${selected.includes(m.id) ? "checked" : ""}>
        <span>${m.body}</span></label>`)}
    </fieldset>
    <label>Planning note (optional)<textarea maxlength="1000" name="note" rows="2">${previous?.input.note}</textarea></label>
    <small>The note appears in the checklist exactly as written.</small>`, "Preview checklist");
}

function disclosure(preview) {
  const { item, agent, note } = preview.input;
  return form("Review local action", html`
    <p>The checklist tool formats selected lines on this device. No model, file access, network requests or charges.</p>
    <section><strong>${item.id} · ${item.title}</strong>
      <small>The ticket ID and title appear in the result.</small>
    </section>
    ${agent ? html`<section><strong>${agent.name} · ${agent.role}</strong>
      <small>Assigned profile only. The tool won’t run ${agent.provider} or follow these instructions.</small>
      <div class="check-text">${agent.instructions || "No instructions"}</div></section>` : ""}
    <section><strong>Selected messages</strong>
      ${preview.messages.map(m => html`<div class="check-text">${m.body}</div>`)}
    </section>
    ${note ? html`<section><strong>Planning note</strong><div class="check-text">${note}</div></section>` : ""}
    <small>Saves one result to this ticket. Nothing is posted to the thread. Approval expires in five minutes.</small>`, "Approve and create");
}

export function setupChecklists({ view, modal, context, request, error }) {
  view.addEventListener("click", async event => {
    const button = event.target.closest("[data-check]");
    if (!button) return;
    const region = button.closest("[data-ticket]");
    const { state } = context;
    const item = state.items.find(t => t.id === region.dataset.ticket);
    const previous = (state.checklists ?? []).filter(c => c.input.item.id === item.id).at(-1);
    const path = "/api/workspace/items/" + encodeURIComponent(item.id) + "/checklist";
    const action = button.dataset.check;
    const route = location.hash;
    function focusResult() {
      if (route === location.hash) {
        const result = document.querySelector("#check-title") ||
          view.querySelector('[data-subtask="' + item.id + '"] a[href="#item/' + item.id + '/check"]');
        result?.focus();
      }
    }
    if (action !== "select") {
      button.disabled = true;
      try {
        await context.post(path, { action, resultID: previous.id, approved: true });
        focusResult();
      } catch (err) { error(err.message); }
      finally { button.disabled = false; }
      return;
    }

    let pending;
    modal.innerHTML = choose(state, item, previous);
    modal.showModal();
    modal.onsubmit = async event => {
      event.preventDefault();
      const form = event.target;
      const values = new FormData(form);
      const submit = form.querySelector('[type="submit"]');
      if (submit.disabled) return;
      submit.disabled = true;
      try {
        if (!pending) {
          const messageIDs = values.getAll("message");
          if (!messageIDs.length) throw new Error("Choose at least one message.");
          const preview = await request(path, {
            action: "preview", messageIDs, note: values.get("note"), previousID: previous?.id || "",
          });
          if (!modal.open || route !== location.hash) return;
          pending = preview.approval;
          modal.innerHTML = disclosure(preview);
          modal.querySelector("h2").focus();
          modal.scrollTop = 0;
          return;
        }
        await context.post(path, { action: "approve", approval: pending, approved: true });
        pending = null;
        modal.close();
        focusResult();
      } catch (err) { error(err.message); }
      finally { submit.disabled = false; }
    };
    modal.addEventListener("close", () => {
      modal.onsubmit = null;
      if (pending) request(path, { action: "cancel", approval: pending }).catch(() => {});
    }, { once: true });
  });
}
