import { html } from "./ui.js";
import { monitor } from "./task-monitor.js";
import { canRequest as hasRequests } from "./request-limit.js";

export const labels = {
  running: "Running", review: "Ready to review", failed: "Run stopped",
  accepted: "Accepted", shared: "Shared in thread",
};

export function taskThread(state, item) {
  const source = state.messages?.find(m => m.id === item.messageID);
  const root = source?.parentID || source?.id;
  return root ? state.messages.filter(m => (m.parentID || m.id) === root) : [];
}

function threadBodies(state, item) {
  return new Map(taskThread(state, item).map(m => [m.id, m.body]));
}

export function stoppedSelection(agent, attempt, result) {
  if (!agent || attempt?.status !== "failed" || attempt.agentID !== agent.id ||
      (attempt.previousID || "") !== (result?.id || "") || (result && result.status !== "review")) return;
  if (result && !attempt.feedback?.trim()) return;
  if (!result && (attempt.feedback || !attempt.messageIDs?.length)) return;
  return { messageIDs: attempt.messageIDs || [], feedback: attempt.feedback || "" };
}

export function task(state, item) {
  const agent = state.agents.find(a => a.id === item.assigneeID && a.provider === "codex");
  const entries = (state.taskResults ?? []).filter(r => r.itemID === item.id);
  const latest = entries.at(-1);
  // A failed revision never replaces a draft. Acceptance and sharing update
  // that draft in place, even if a later attempt is last in the file.
  const result = entries.findLast(r => ["review", "accepted", "shared"].includes(r.status));
  const decided = result?.status === "accepted" || result?.status === "shared";
  const running = latest?.status === "running" || monitor.pending.has(item.id);
  const saved = monitor.get(state, item);
  const draft = !running && monitor.draft(state, item);
  const canRequest = agent && item.status !== "done" && !decided;
  const ready = state.codex?.unlocked && state.codex.ready && hasRequests(state.codex);
  const prepare = !saved && !draft && !running && canRequest && ready && !state.reviewAvailable;

  function recover(attempt, thread) {
    if (!prepare || attempt?.itemID !== item.id) return;
    const selection = stoppedSelection(agent, attempt, result);
    if (!selection) return;
    const ids = selection.messageIDs;
    if (ids.length > 5 || new Set(ids).size !== ids.length) return;
    if (ids.length) {
      thread ??= threadBodies(state, item);
      if (!ids.every(id => thread.has(id))) return;
    }
    return selection;
  }
  return {
    agent, entries, latest, result, current: decided ? result : latest,
    running, saved, draft, canRequest, ready, prepare, recover,
  };
}

const pageSize = 5;
const clock = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "medium" });
function time(value) {
  return value ? html`<time datetime="${value}">${clock.format(new Date(value))}</time>` : "";
}

function runLabel(run, result) {
  // The saved note distinguishes an interruption, a stop and an unconfirmed
  // result. Use its first sentence for display only.
  if (run.status === "failed") return run.log?.split(". ", 1)[0] || "Stopped";
  if (run.status === "review" && run !== result) return "Earlier draft";
  return labels[run.status];
}

export function taskHistory(state, item, before = 0) {
  if (state.reviewAvailable || !state.codex?.unlocked) return "";
  const { entries, result, recover } = task(state, item);
  const end = before > 0 && before < entries.length ? before : entries.length;
  const start = Math.max(0, end - pageSize);
  const numbers = new Map(entries.map((r, i) => [r.id, i + 1]));
  const thread = threadBodies(state, item);

  function row(run) {
    const number = numbers.get(run.id);
    const parent = numbers.get(run.previousID);
    const field = (title, value) => html`<div><strong>${title}</strong><div class="check-text" dir="auto">${value}</div></div>`;
    return html`<li>
      <details>
        <summary><strong>Run ${number} · ${runLabel(run, result)}</strong>
          <small>${parent ? "Revision of run " + parent + " · " : ""}${time(run.createdAt)}</small>
        </summary>
        <div class="run-details">
          <div>${run.agentName} · ${run.agentID} · ${run.model}</div>
          ${run.status === "failed" ? html`<div class="run-note">${run.log}</div>` : ""}
          ${run.acceptedAt ? html`<div>Accepted locally · ${time(run.acceptedAt)}</div>` : ""}
          ${run.messageIDs?.length ? run.messageIDs.map(id => field("Message " + id, thread.get(id) ?? "Unavailable")) :
            html`<small>No thread messages selected.</small>`}
          ${run.feedback ? field("Feedback", run.feedback) : ""}
          ${run.text ? field("Result", run.text) : ""}
          ${recover(run, thread) ? html`<button type="button" data-restore="${number}">Recover choices from run ${number}</button>` : ""}
        </div>
      </details>
    </li>`;
  }

  return html`<section class="task-history">
    <header><h2 id="dialog-title" tabindex="-1">Run history · ${item.id}</h2>
      <button type="button" data-action="cancel">Close</button></header>
    <div>${item.title}</div>
    <small>Runs may use your ChatGPT allowance or credits. Charges may apply even if you stop. Recovery needs a new preview and approval.</small>
    <ol>${entries.slice(start, end).reverse().map(row)}</ol>
    ${start > 0 || end < entries.length ? html`<div class="activity-pages">
      ${end < entries.length ? html`<button data-before="${end + pageSize}">Newer runs</button>` : ""}
      ${start > 0 ? html`<button data-before="${start}">Older runs</button>` : ""}
    </div>` : ""}
    <div class="form-error" role="alert" hidden></div>
  </section>`;
}
