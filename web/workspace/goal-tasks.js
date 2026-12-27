import { canRequest, sessionNote } from "./request-limit.js";
import { monitor } from "./task-monitor.js";
import { stoppedSelection } from "./tasks.js";
import { html } from "./ui.js";

// Keep prompts, result text and approval IDs out of the project overview.
export function goalTasks(state, items, tasks) {
  const agents = new Map(state.agents.filter(a => a.provider === "codex").map(a => [a.id, a]));
  if (state.reviewAvailable || ![...items.values()].some(item => tasks.has(item.id) && agents.has(item.assigneeID))) {
    return { header: "", action: () => "" };
  }
  const codex = state.codex;
  if (!codex?.unlocked || !codex.ready) {
    return { header: html`<p>Codex tasks need a connected owner. <a href="#agents">Open Agents</a> to check setup.</p>`, action: () => "" };
  }
  const active = monitor.active(state);
  const latest = new Map(), prior = new Map();
  for (const result of state.taskResults ?? []) {
    latest.set(result.itemID, result);
    if (result.text && result.status !== "failed") prior.set(result.itemID, result);
  }
  const busy = [...active].map(id => items.has(id)
    ? html`<a href="#item/${id}/task${tasks.has(id) ? "/goal" : ""}">${id}</a>`
    : "another project");
  const header = html`<div class="goal-limit" data-codex-limit>
    <strong>Codex · ${active.size} of ${codex.taskLimit ?? 1} active</strong>
    ${active.size ? html`<span>Profile busy with ${busy}. Keep other drafts in this window.</span>` : ""}
    <span>Preview each text request before approval. Nothing is queued or retried automatically.</span>
    ${sessionNote(codex) ? html`<span>${sessionNote(codex)}</span>` : ""}
  </div>`;
  function action(id) {
    const item = items.get(id), task = tasks.get(id), agent = agents.get(item.assigneeID);
    const last = latest.get(id), result = prior.get(id);
    const row = body => html`<div class="goal-actions goal-local" data-goal-task data-item="${id}" tabindex="-1">${body}</div>`;
    if (active.has(id)) return row(last?.status === "running"
      ? html`<button data-task="cancel" data-result="${last.id}">Stop run</button><span>Stopping cannot undo usage or charges.</span>`
      : "Starting Codex…");
    if (!agent || task.readiness !== "ready") return "";
    if (task.parent.status === "done") return row("Reopen this goal to prepare a request.");
    if (!state.planRevisions?.[task.parent.id]) return "";
    if (result?.status === "accepted" || result?.status === "shared") return row("Codex · " + (result.status === "shared" ? "Shared" : "Accepted"));
    const held = monitor.get(state, item);
    if (held) return row(html`
      ${held.goalRevision ? html`<button data-task="review">Review preview</button>` : html`<a href="#item/${id}/task/goal">Review preview on ticket</a>`}
      <button data-task="discard">Discard preview</button>
      <span>Unapproved · Expires ${new Date(held.expiresAt).toLocaleTimeString()}</span>`);
    if (monitor.draft(state, item)) return row(html`<button data-task="draft">Open draft</button>
      <button data-task="discard">Discard draft</button><span>Needs new preview</span>`);
    if (!canRequest(codex)) return "";
    if (stoppedSelection(agent, last, result)) return row(html`<button data-task="recover">Recover stopped request</button>`);
    if (result) return "";
    return row(active.size ? html`<button data-task="compose">Prepare local draft</button>`
      : html`<button data-task="select">Prepare Codex request…</button>`);
  }
  return { header, action };
}
