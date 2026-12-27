import { html } from "./ui.js";
import { taskIndex } from "./readiness.js";

const outcomes = {
  backlog: "Git backlog", running: "Running", failed: "Stopped or failed",
  review: "Ready for review", accepted: "Accepted locally",
};

// Only a checkout can produce Git briefs. A saved profile is a routing label,
// never a credential or permission to start its provider.
export function goalTools(state, tasks) {
  const items = new Map(state.items.map(item => [item.id, item]));
  const agents = new Map(state.agents.map(agent => [agent.id, agent]));
  const reviews = new Map(state.reviews?.map(row => [row.itemID, row]));
  const checks = new Set(state.checklists?.map(check => check.input.item.id));
  const busy = new Set(state.reviews?.filter(row => row.status === "running" && row.worker)
    .map(row => items.get(row.itemID)?.assigneeID));
  const free = (state.localJobLimit || 0) - (state.localJobsActive || 0);
  function candidate(id) {
    const item = items.get(id), task = tasks.get(id);
    const agent = agents.get(item.assigneeID), review = reviews.get(id);
    if (!task || task.readiness !== "ready" || task.parent.status === "done" ||
        !["backlog", "in_progress"].includes(item.status)) return {};
    if (!state.reviewAvailable) return { checklist: item.messageID && !checks.has(id) };
    if (review?.stale) return { reason: "The linked review uses earlier ticket text." };
    if (review?.edit || review?.handoff || (review && !["backlog", "failed"].includes(review.status))) return {};
    if (agent?.provider !== "demo") return { reason: agent ? "Use the assigned provider separately." : "Assign a Local demo profile to prepare a brief." };
    if (busy.has(agent.id)) return { reason: "This assignee already has a running brief." };
    return { item, agent, review };
  }
  function choices(plan) {
    return plan.tasks.map(task => candidate(task.itemID)).filter(row => row.item);
  }
  function control(plan) {
    if (!state.reviewAvailable || !choices(plan).length) return "";
    return html`<button type="button" data-briefs="${plan.parentID}" ${free > 0 ? "" : "disabled"}>${free > 0 ? "Prepare local briefs…" : "All workers busy"}</button>`;
  }
  function local(id) {
    const review = reviews.get(id);
    return review && !review.edit && !review.handoff;
  }
  function action(id) {
    const { checklist, reason } = candidate(id);
    if (checklist) return html`<div data-ticket="${id}" class="goal-actions"><button data-check="select">Prepare checklist…</button></div>`;
    const review = reviews.get(id);
    if (!local(id) && !reason) return "";
    return html`<div class="goal-actions goal-local" data-review="${id}">
      ${reason ? html`<span>${reason}</span>` : ""}
      ${local(id) ? html`<a href="/#${review.ticketID}" data-open-git>Git ${review.ticketID} · ${outcomes[review.status]}</a>
        ${review.worker ? html`<span>${review.worker}</span>` : ""}
        ${review.status === "running" && review.runID ? html`<button data-stop-brief="${id}">Stop this job</button>` : ""}` : ""}
    </div>`;
  }
  return { free, choices, control, action, local };
}

export function setupGoalJobs({ view, modal, context, exchange, error }) {
  // Keep the workspace responsive during long Git operations. The live reader
  // observes independent completions. Never apply an older response over it.
  async function submit(button, path, payload) {
    button.disabled = true;
    try {
      await exchange(path, payload);
    } catch (err) {
      if (!modal.open) error(err instanceof TypeError ? "Check the latest job status before retrying." : err.message);
    } finally {
      if (button.isConnected) button.disabled = false;
    }
  }

  view.addEventListener("click", event => {
    const button = event.target.closest("[data-briefs], [data-stop-brief]");
    const state = context.state;
    if (!button || button.disabled || !state.reviewAvailable) return;
    const stop = button.dataset.stopBrief;
    if (stop) {
      const row = state.reviews.find(r => r.itemID === stop);
      if (row?.worker && row.runID && row.status === "running" && !row.edit && !row.handoff) {
        submit(button, "/api/tickets/" + row.ticketID + "/cancel", {runID: row.runID});
      }
      return;
    }
    const id = button.dataset.briefs;
    const plan = state.plans.find(p => p.parentID === id);
    const tools = goalTools(state, taskIndex(state));
    if (!plan || tools.free < 1) return;
    const options = tools.choices(plan);
    modal.innerHTML = html`<form class="check-form">
      <h2 id="dialog-title">Approve local briefs</h2>
      <p>Choose ${tools.free === 1 ? "one job" : "up to two jobs"}, one per assignee. Each checked ticket starts one offline brief. Nothing is queued.</p>
      <p>Each worker copies the text below into a local Git ticket and writes a Markdown brief under docs/tasks on a separate branch from the current commit. Anyone with local access can read this text.</p>
      <small>No profile instructions, models, charges, merges or pushes. Review each result separately. Project status stays unchanged.</small>
      ${options.map(({item, agent, review}, index) => html`<section>
        <strong>${item.id} · ${agent.name}</strong>
        <div class="check-text" dir="auto" tabindex="0">${item.title}${item.description ? "\n\n" + item.description : ""}</div>
        ${review?.status === "failed" ? html`<small>A prior attempt may have left a branch. Check Git before retrying.</small>` : ""}
        <label class="check-option"><input type="checkbox" value="${index}">
          <span>Approve ${item.id} · ${review ? (review.status === "failed" ? "Retry " : "Git ") + review.ticketID : "New Git ticket"}</span></label>
      </section>`)}
      <div class="form-error" role="alert" hidden></div>
      <div class="modal-actions"><button type="button" data-action="cancel" autofocus>Cancel</button>
        <button type="submit" class="primary" disabled>Start selected briefs</button></div>
    </form>`;
    const form = modal.querySelector("form");
    const inputs = [...form.querySelectorAll("input")];
    const chosen = () => inputs.filter(box => box.checked).map(box => options[box.value]);
    form.onchange = () => {
      const selected = chosen();
      form.querySelector("[type=submit]").disabled = !selected.length;
      for (const box of inputs) {
        box.disabled = !box.checked && (selected.length >= tools.free ||
          selected.some(row => row.agent.id === options[box.value].agent.id));
      }
    };
    form.onsubmit = e => {
      e.preventDefault();
      const jobs = chosen().map(({item, review}) => ({
        itemID: item.id, ticketID: review?.ticketID || "", runID: review?.runID || "", approved: true,
      }));
      if (!jobs.length || jobs.length > tools.free || !button.isConnected) return;
      modal.close();
      submit(button, "/api/workspace/items/" + id + "/briefs", {revision: state.planRevisions[id], jobs});
    };
    modal.showModal();
  });
}
