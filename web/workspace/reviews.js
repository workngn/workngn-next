import { desktopHandlers } from "./desktop.js";
import { html, icon } from "./ui.js";

const labels = {
  backlog: "Not started", running: "Running", prepared: "Copy prepared", review: "Needs review",
  accepted: "Accepted locally", failed: "Stopped", cancelled: "Cancelled", interrupted: "Interrupted",
};

function linked(state, item) {
  return state.reviews?.find(row => row.itemID === item.id);
}

export function reviewPanel(state, item) {
  if (!state.reviewAvailable) {
    if (!state.codex?.desktop || !desktopHandlers()?.copy) return "";
    return html`<section class="checklist" aria-labelledby="copy-title">
      <header><span class="check-icon">${icon("code")}</span>
        <div><h3 id="copy-title">Checkout project</h3>
        <small>Separate local copy</small></div>
      </header>
      <p>Choose a project in the open Git window and review the saved title and description. Leave out secrets. Messages, assignments and results stay here.</p>
      <button id="copy-ticket" data-id="${item.id}">Copy to checkout…</button>
      <small role="status"></small>
    </section>`;
  }
  const review = linked(state, item);
  if (!review && item.status === "done") return "";
  const canShare = review?.status === "accepted" && review.summary && !review.edit && !review.handoff && !review.replyID && !review.stale;
  return html`<section class="checklist" data-review="${item.id}" aria-labelledby="review-title">
    <header><span class="check-icon">${icon("code")}</span>
      <div><h3 id="review-title">Git review</h3>
      <small>${review ? "Git ticket " + review.ticketID + " · " + labels[review.status] : "Separate local ticket"}</small></div>
    </header>
    ${!review ? html`
      <p>Copy this title and description to the Git backlog. Anyone with local access can read them. Leave out secrets.</p>
      <div class="check-text" tabindex="0" dir="auto">${item.title}${item.description ? "\n\n" + item.description : ""}</div>
      <small>Your project status and assignment stay the same. This starts no job and posts no reply.</small>
      <button id="review-create">Create Git review</button>` : html`
      ${review.stale ? html`<p>The project ticket changed. This review uses the original title and description.</p>` : ""}
      ${state.codex?.desktop && review.status === "backlog" && !review.edit && !review.handoff && !review.stale && item.status !== "done" ?
        html`<small>For a supervised edit, open this review in the Mac Git window and choose files for Codex before starting the offline brief. Switching and sending require separate confirmation.</small>` : ""}
      ${review.edit ? html`<small>Private edit. Open the latest review in the connected Mac Git window to view changes or share the summary.</small>` : ""}
      ${review.handoff ? html`<small>Private file handoff. Use the Mac Git window to review changes or share the summary.</small>` : ""}
      ${canShare ? html`<p>Share just the acceptance summary with the original thread. The diff and ticket contents stay out of the reply.</p>` : ""}
      <div class="check-actions">
        <a class="back" id="review-open" href="/#${review.ticketID}">Open Git review ${review.ticketID} ${icon("arrow")}</a>
        ${canShare ? html`<button id="review-share">Preview reply</button>` : ""}
        ${review.replyID ? html`<a class="back" id="review-reply" href="#thread/${review.threadID}/${review.replyID}/review">View shared reply ${icon("arrow")}</a>` : ""}
      </div>`}
  </section>`;
}

export function setupReviews({ view, modal, context, error, drafts }) {
  let copying = false;
  view.addEventListener("click", async event => {
    const copy = event.target.closest("#copy-ticket");
    if (copy && event.isTrusted && !copying && !modal.open) {
      const { workspaceID, items, reviewAvailable, codex } = context.state;
      const item = items.find(row => row.id === copy.dataset.id);
      const handler = desktopHandlers()?.copy;
      if (!item || !handler || !codex?.desktop || reviewAvailable) return;
      copying = true;
      copy.setAttribute("aria-disabled", "true");
      const note = copy.nextElementSibling;
      note.textContent = "";
      const check = "Couldn’t confirm the copy. Check the destination and refresh this ticket before trying again.";
      try {
        const { id, title, description } = item;
        const result = await handler.postMessage({ workspaceID, id, title, description });
        if (result === "unavailable") {
          note.textContent = "Use File → Open Git Checkout… first. Wait for the checkout to finish opening, close any prompts and try again.";
        } else if (result !== "finished") note.textContent = check;
      } catch {
        note.textContent = check;
      } finally {
        copying = false;
        copy.removeAttribute("aria-disabled");
        if (copy.isConnected) copy.focus();
      }
      return;
    }
    const button = event.target.closest("#review-create, #review-share, #review-open, [data-open-git]");
    if (!button) return;
    const id = button.closest("[data-review]").dataset.review;
    const item = context.state.items.find(i => i.id === id);
    if (!item || !context.state.reviewAvailable) return;
    const path = "/api/workspace/items/" + id + "/review";
    if (button.id === "review-open" || button.hasAttribute("data-open-git")) {
      if ([...drafts.values()].some(Boolean) && !event.metaKey && !event.ctrlKey && !event.shiftKey) {
        event.preventDefault();
        modal.innerHTML = html`<form class="check-form">
          <h2 id="dialog-title">Leave your drafts?</h2>
          <p>Opening Git review here will discard unsent drafts in this workspace.</p>
          <div class="modal-actions"><button type="button" data-action="cancel" autofocus>Stay here</button>
            <a class="back" href="${button.getAttribute("href")}">Leave and open Git review</a></div>
        </form>`;
        modal.showModal();
      }
      return;
    }
    if (button.id === "review-create") {
      if (button.disabled) return;
      button.disabled = true;
      try {
        await context.post(path, { action: "create", expectedItem: item });
        if (view.querySelector("[data-review]")?.dataset.review === id) view.querySelector("#review-open")?.focus();
      } catch (err) {
        button.disabled = false;
        error(err.message);
      }
      return;
    }

    const review = linked(context.state, item);
    if (!review?.summary || review.stale || review.edit || review.handoff || review.replyID) return;
    const channel = context.state.channels.find(c => c.id === review.channelID);
    modal.innerHTML = html`<form class="check-form">
      <h2 id="dialog-title">Share this reply?</h2>
      <p>Post as you in the original thread in #${channel.name}. Anyone with access to this workspace can read the reply.</p>
      <div class="check-text">${review.summary}</div>
      <div class="form-error" role="alert" hidden></div>
      <div class="modal-actions"><button type="button" data-action="cancel" autofocus>Cancel</button>
        <button type="submit" class="primary" id="review-confirm">Share in thread</button></div>
    </form>`;
    modal.showModal();
    const form = modal.querySelector("form");
    form.onsubmit = async submit => {
      submit.preventDefault();
      const confirm = form.querySelector("#review-confirm");
      if (confirm.disabled) return;
      confirm.disabled = true;
      try {
        await context.post(path, { action: "share", ticketID: review.ticketID, approved: true, summary: review.summary });
        modal.close();
        if (view.querySelector("[data-review]")?.dataset.review === id) view.querySelector("#review-reply")?.focus();
      } catch (err) {
        confirm.disabled = false;
        error(err.message);
      }
    };
  });
}
