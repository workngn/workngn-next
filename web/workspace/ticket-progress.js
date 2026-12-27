import { html, statuses } from "./ui.js";

function update(state, item) {
  const id = item.assigneeID;
  const agent = state.agents.find(a => a.id === id);
  const owner = !id ? "Unassigned" : id === "me" ? "Assigned to You" : "Assigned to " + agent.name + " (" + id + ")";
  const last = state.progress?.findLast(p => p.itemID === item.id);
  return {
    expectedBody: item.id + " · " + statuses[item.status] + "\n" + owner,
    sourceID: item.messageID,
    previousReplyID: last?.replyID || "",
    activityCount: state.ticketActivity?.[item.id]?.length || 0,
  };
}

function destination(source, replyID) {
  return "#thread/" + (source.parentID || source.id) + "/" + replyID + "/source";
}

export function progressControls(state, item, source) {
  if (!source || state.reviewAvailable) return "";
  const { previousReplyID, expectedBody } = update(state, item);
  const posted = state.messages.find(m => m.id === previousReplyID)?.body === expectedBody;
  return html`<div class="progress-actions">
    ${posted ? html`<small>Current progress posted</small>` :
      html`<button type="button" data-progress="${item.id}" aria-haspopup="dialog">Share progress…</button>`}
    ${previousReplyID ? html`<a class="back" href="${destination(source, previousReplyID)}">View last update</a>` : ""}
  </div>`;
}

export function setupProgress({ view, modal, context, request, navigate, error, blocked }) {
  view.addEventListener("click", event => {
    const button = event.target.closest("[data-progress]");
    const state = context.state;
    if (!button || blocked() || state.reviewAvailable) return;
    const item = state.items.find(t => t.id === button.dataset.progress);
    const source = state.messages.find(m => m.id === item.messageID);
    const channel = state.channels.find(c => c.id === source.channelID);
    const reviewed = update(state, item);
    modal.innerHTML = html`<form class="check-form">
      <h2 id="dialog-title">Share ticket progress</h2>
      <p>Post this reply in #${channel.name} · thread ${source.parentID || source.id}?</p>
      <blockquote id="progress-preview">${reviewed.expectedBody}</blockquote>
      <small>The reply links to ${item.id}. Only the status and assignment shown above will be posted.</small>
      <div role="alert" class="form-error" hidden></div>
      <div class="modal-actions">
        <button type="button" data-action="cancel">Cancel</button>
        <button type="submit" class="primary" aria-describedby="progress-preview">Post reply</button>
      </div>
    </form>`;
    const form = modal.querySelector("form");
    const cancel = form.querySelector("[data-action=cancel]");
    const submit = form.querySelector("[type=submit]");
    form.onsubmit = async event => {
      event.preventDefault();
      if (submit.disabled) return;
      cancel.disabled = submit.disabled = true;
      try {
        const reply = await request("/api/workspace/items/" + item.id + "/progress", { ...reviewed, approved: true });
        if (modal.open && form.isConnected) navigate(destination(source, reply));
      } catch (err) {
        if (!modal.open || !form.isConnected) return;
        error(err.message);
        cancel.disabled = false;
        cancel.focus();
      }
    };
    modal.showModal();
    cancel.focus();
  });
}
