import { html } from "./ui.js";

// This is a routing hint. The Git window alone verifies owner access,
// session limits, the selected files and the exact request before sending.
function nextStep(state, item, review) {
  if (review?.status === "running") {
    return ["Run in progress", review.edit
      ? "Open this Git review in the connected Mac window to monitor it or choose Stop run. Stopping cannot undo charges."
      : "Open the Git review to monitor the active job."];
  }
  if (review?.stale || review?.closed || item.status === "done") {
    return [review?.stale ? "Project ticket changed" : "Project ticket closed", [
      review?.stale && "Compare the title and description with the original in Git review. They must match to continue. For a different request, create a new project ticket.",
      (review?.closed || item.status === "done") && "Reopen the project ticket if work should continue.",
    ].filter(Boolean).join(" ")];
  }
  if (state.checkout === "offline") {
    return ["Codex is off", "Save drafts and close the Git window. Use File → Open Git Checkout… and select Connect Codex for this checkout. Return to this ticket to continue."];
  }
  if (review?.edit && ["review", "accepted"].includes(review.status)) {
    return review.status === "review" ? ["Ready for review", "Inspect the changes in the connected Mac Git window before accepting or requesting a revision."]
      : ["Accepted locally", "Open the connected Mac Git window to inspect the accepted changes."];
  }
  if (state.checkout === "busy") {
    return ["Checkout busy", "Wait for the active job to finish, then check the checkout again. Nothing is queued."];
  }
  if (!review) {
    return ["Supervised Codex edit", "Create the Git review below, then open it in the Mac Git window. Assignment alone does not select files or authorize a run."];
  }
  if (review.edit) {
    return review.status === "backlog" ? ["Files selected", "Open Git review to preview the request and check the account and cost. Sending requires approval."]
      : ["Run stopped", "Check usage and the run log in Git review. Retrying requires a new preview and approval."];
  }
  return ["Choose files next", "Open the Mac Git review and choose files for Codex before starting the offline brief. Switching and sending require separate confirmation. Charges may apply."];
}

export function checkoutGuide(state, item, review) {
  if (!state.codex?.desktop || !state.reviewAvailable || review?.handoff) return "";
  if (!review && !state.agents?.some(a => a.id === item.assigneeID && a.provider === "codex")) return "";
  if (review && !review.edit && !["backlog", "running"].includes(review.status)) return "";
  const [title, guidance] = nextStep(state, item, review);
  return html`<div class="checkout-guide">
    <div><strong>${title}</strong><small>${guidance}</small></div>
    <div class="check-actions">
      <button type="button" id="check-checkout">Check checkout</button>
      ${review?.stale || review?.closed || item.status === "done"
        ? html`<button type="button" data-action="edit" data-id="${item.id}">Edit project ticket</button>` : ""}
    </div>
    <small role="status"></small>
  </div>`;
}
