import { checkoutGuide } from "./checkout-guide.js";
import { desktopHandlers } from "./desktop.js";
import { html, icon } from "./ui.js";

const labels = {
  backlog: "Not started", running: "Running", prepared: "Copy prepared", review: "Needs review",
  accepted: "Accepted locally", failed: "Stopped", cancelled: "Cancelled", interrupted: "Interrupted",
};

function linked(state, item) {
  return state.reviews?.find(row => row.itemID === item.id);
}

// The project workspace receives only review metadata. Keep the dashboard
// independent of the Git window's owner connection and private edit content.
export function reviewActivity(state) {
  if (!state.reviewAvailable) return "";
  const edits = (state.reviews || []).filter(r => r.edit && !r.handoff);
  if (!edits.length) return "";
  const projects = new Map(state.projects.map(p => [p.id, p.name]));
  const items = new Map(state.items.map(item => [item.id, item]));
  const rank = r => r.status === "running" ? 0 : r.status === "accepted" ? 2 : 1;
  const rows = edits.reverse().sort((a, b) => rank(a) - rank(b)).flatMap(review => {
    const item = items.get(review.itemID);
    const project = projects.get(item?.projectID);
    if (!project || !/^WNG-[1-9][0-9]*$/.test(review.ticketID) || !/^WNG-[1-9][0-9]*$/.test(item.id)) return [];
    const status = review.status === "failed" ? "Stopped or failed" : labels[review.status];
    const notes = [review.stale && "Ticket changed", review.closed && "Ticket closed", review.replyID && "Shared"].filter(Boolean);
    return html`<li data-edit-item="${item.id}">
      <div><strong>${project}</strong>
        <a href="#item/${item.id}/review">Project ticket ${item.id}</a></div>
      <div><b>${status}</b>${notes.length ? html`<small>${notes.join(" · ")}</small>` : ""}</div>
      <a href="/#${review.ticketID}" data-open-git>Open Git review ${review.ticketID} ${icon("arrow")}</a>
    </li>`;
  });
  if (!rows.length) return "";
  return html`<section class="git-activity" aria-labelledby="git-activity-title">
    <h3 id="git-activity-title">Checkout edits · ${rows.length}</h3>
    <p class="agent-muted">Open the local Git review to inspect changes. Sending a request and accepting an edit require separate approval.</p>
    <ul>${rows.slice(0, 5)}</ul>
    ${rows.length > 5 ? html`<details><summary>More edits (${rows.length - 5})</summary><ul>${rows.slice(5)}</ul></details>` : ""}
  </section>`;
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
  const guide = checkoutGuide(state, item, review);
  const canShare = review?.status === "accepted" && review.summary && !review.edit && !review.handoff && !review.replyID && !review.stale;
  return html`<section class="checklist" data-review="${item.id}" aria-labelledby="review-title">
    <header><span class="check-icon">${icon("code")}</span>
      <div><h3 id="review-title">Git review</h3>
      <small>${review ? "Git ticket " + review.ticketID + " · " + labels[review.status] : "Separate local ticket"}</small></div>
    </header>
    ${guide}
    ${!review ? html`
      <p>Copy this title and description to the Git backlog. Anyone with local access can read them. Leave out secrets.</p>
      <div class="check-text" tabindex="0" dir="auto">${item.title}${item.description ? "\n\n" + item.description : ""}</div>
      <small>Your project status and assignment stay the same. This starts no job and posts no reply.</small>
      <button id="review-create">Create Git review</button>` : html`
      ${review.stale && (!guide || review.status === "running") ? html`<p>The project ticket changed. This review uses the original title and description.</p>` : ""}
      ${review.edit && !state.codex?.desktop ? html`<small>Private edit. Open the latest review in the connected Mac Git window to view changes or share the summary.</small>` : ""}
      ${review.handoff ? html`<small>Private file handoff. Use the Mac Git window to review changes or share the summary.</small>` : ""}
      ${canShare ? html`<p>Share just the acceptance summary with the original thread. The diff and ticket contents stay out of the reply.</p>` : ""}
      <div class="check-actions">
        <a class="back" id="review-open" href="/#${review.ticketID}">Open Git review ${review.ticketID} ${icon("arrow")}</a>
        ${canShare ? html`<button id="review-share">Preview reply</button>` : ""}
        ${review.replyID ? html`<a class="back" id="review-reply" href="#thread/${review.threadID}/${review.replyID}/review">View shared reply ${icon("arrow")}</a>` : ""}
      </div>`}
  </section>`;
}

export function setupReviews({ view, agents, modal, context, error, drafts, request, render }) {
  let copying = false;
  agents.addEventListener("click", handleReview);
  view.addEventListener("click", handleReview);
  async function handleReview(event) {
    const check = event.target.closest("#check-checkout");
    if (check) {
      if (check.disabled) return;
      const id = check.closest("[data-review]").dataset.review;
      const note = check.closest(".checkout-guide").querySelector("[role=status]");
      check.disabled = true;
      note.textContent = "Checking checkout…";
      try {
        await request("/api/workspace?checkout");
        if (!check.isConnected) return;
        render();
        if (view.querySelector("[data-review]")?.dataset.review !== id) return;
        const updated = view.querySelector(".checkout-guide");
        if (updated) {
          updated.querySelector("[role=status]").textContent = "Checkout readable. Ticket refreshed.";
          updated.querySelector("button").focus();
        } else view.querySelector("#review-open")?.focus();
      } catch (err) {
        if (!check.isConnected) return;
        check.closest(".checkout-guide").firstElementChild.hidden = true;
        note.textContent = err.name === "WorkspaceChanged" ? err.message :
          "Couldn’t verify the checkout. Save drafts and check the original folder. If it moved, reopen it with File → Open Git Checkout…";
        check.disabled = false;
        check.focus();
      }
      return;
    }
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
    const id = button.closest("[data-edit-item]")?.dataset.editItem || button.closest("[data-review]").dataset.review;
    const item = context.state.items.find(i => i.id === id);
    if (!item || !context.state.reviewAvailable) {
      event.preventDefault();
      return;
    }
    const path = "/api/workspace/items/" + id + "/review";
    if (button.id === "review-open" || button.hasAttribute("data-open-git")) {
      const current = linked(context.state, item);
      if (!current || button.getAttribute("href") !== "/#" + current.ticketID) {
        event.preventDefault();
        error("This Git review changed. Refresh and check the ticket.");
        return;
      }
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
  }
}
