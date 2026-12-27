import { canRequest, matchesCount, validCount } from "./request-limit.js";
import { html } from "./ui.js";

// Approval identifiers remain in this window. The server independently
// checks ownership, expiry and the exact input before consuming one.
export class TaskMonitor {
  held = new Map();
  drafts = new Map();
  pending = new Set();

  discard(id) {
    clearTimeout(this.held.get(id)?.timer);
    this.held.delete(id);
    this.drafts.delete(id);
  }

  clear() {
    for (const id of this.held.keys()) this.discard(id);
    this.drafts.clear();
  }

  reconcile(state) {
    for (const id of [...this.held.keys(), ...this.drafts.keys()]) {
      const item = state.items.find(row => row.id === id);
      if (!item) this.discard(id);
      else {
        this.get(state, item);
        this.draft(state, item);
      }
    }
  }

  context(state, item) {
    const agent = state.agents.find(a => a.id === item.assigneeID);
    const last = state.taskResults?.findLast(r => r.itemID === item.id);
    const prior = state.taskResults?.findLast(r => r.itemID === item.id && r.text && r.status !== "failed");
    return JSON.stringify([state.workspaceID, item, agent, last?.id, last?.status, prior?.id, prior?.status]);
  }

  keep(state, item, preview, selection, onExpire) {
    const id = item.id;
    this.discard(id);
    const saved = { preview, selection, context: this.context(state, item) };
    this.held.set(id, saved);
    if (onExpire) saved.timer = setTimeout(() => {
      if (this.held.get(id) !== saved) return;
      this.toDraft(id, saved);
      onExpire();
    }, Date.parse(preview.expiresAt) - Date.now());
  }

  // Only message references and the owner's feedback survive a timeout.
  // A new preview must rebuild the actual request from current state.
  toDraft(id, { selection, context, preview }) {
    this.discard(id);
    if (selection) this.drafts.set(id, {
      selection: { messageIDs: [...selection.messageIDs], feedback: selection.feedback },
      context, limit: preview.requestLimit,
    });
  }

  saveDraft(state, item, selection) {
    if (!state.codex?.unlocked || !state.codex.ready || state.reviewAvailable || !validCount(state.codex)) return;
    this.toDraft(item.id, { selection, context: this.context(state, item), preview: state.codex });
    return this.draft(state, item);
  }

  get(state, item) {
    const codex = state.codex;
    if (!codex?.unlocked || !codex.ready || state.reviewAvailable) this.clear();
    const saved = this.held.get(item.id);
    if (!saved) return;
    const { preview, context } = saved;
    if (preview.goalRevision && !Object.values(state.planRevisions ?? {}).includes(preview.goalRevision)) {
      this.toDraft(item.id, saved);
      return;
    }
    const expires = Date.parse(preview.expiresAt);
    if (context === this.context(state, item) && validCount(codex) && validCount(preview) &&
        codex.requestLimit === preview.requestLimit && Number.isFinite(expires)) {
      if (expires > Date.now() && matchesCount(codex, preview)) return preview;
      if (expires <= Date.now() || codex.remainingRequests < preview.remainingRequests) {
        this.toDraft(item.id, saved);
        return;
      }
    }
    this.discard(item.id);
  }

  draft(state, item) {
    const saved = this.drafts.get(item.id);
    if (!saved) return;
    const codex = state.codex;
    const source = state.messages?.find(m => m.id === item.messageID);
    const root = source?.parentID || source?.id;
    if (codex?.unlocked && codex.ready && !state.reviewAvailable && validCount(codex) &&
        codex.requestLimit === saved.limit && saved.context === this.context(state, item) &&
        saved.selection.messageIDs.every(id => root && state.messages.some(m => m.id === id && (m.parentID || m.id) === root))) {
      return saved.selection;
    }
    this.drafts.delete(item.id);
  }

  active(state) {
    const ids = new Set(this.pending);
    for (const result of state.taskResults ?? []) {
      if (result.status === "running") ids.add(result.itemID);
    }
    return ids;
  }
}

export const monitor = new TaskMonitor();

export function stoppedSelection(agent, attempt, result, hasMessage) {
  if (!agent || attempt?.status !== "failed" || attempt.agentID !== agent.id ||
      (attempt.previousID || "") !== (result?.id || "") || (result && result.status !== "review")) return;
  if (result && !attempt.feedback?.trim()) return;
  if (!result && (attempt.feedback || !attempt.messageIDs?.length)) return;
  const ids = attempt.messageIDs || [];
  if (ids.length > 5 || new Set(ids).size !== ids.length || (hasMessage && !ids.every(hasMessage))) return;
  return { messageIDs: ids, feedback: attempt.feedback || "" };
}

// A run's saved note is private. Only these fixed outcome labels belong in
// the directory, even when an older workspace contains an unfamiliar note.
function stoppedLabel(run) {
  if (run.log?.startsWith("Interrupted.")) return "Interrupted";
  if (run.log?.startsWith("No confirmed result.")) return "No confirmed result";
  return "Stopped";
}

export function taskActivity(state) {
  if (state.reviewAvailable || !state.codex?.unlocked) return "";
  const active = monitor.active(state);
  const projects = new Map(state.projects?.map(p => [p.id, p.name]));
  const agents = new Map(state.agents?.filter(a => a.provider === "codex").map(a => [a.id, a]));
  const latest = new Map(), results = new Map();
  for (const run of state.taskResults ?? []) {
    if (run.status === "review" || run.status === "accepted" || run.status === "shared") results.set(run.itemID, run);
    // Move later attempts to the end, even when they revise an old ticket.
    latest.delete(run.itemID);
    latest.set(run.itemID, run);
  }
  const items = new Map(state.items.map(item => [item.id, item]));
  const order = new Set([...active, ...[...latest.keys()].reverse(), ...monitor.held.keys(), ...monitor.drafts.keys()]);
  const running = [], stopped = [], saved = [];
  let roots;
  for (const id of order) {
    const item = items.get(id);
    if (!item) continue;
    const run = latest.get(id), result = results.get(id);
    if (result?.status === "accepted" || result?.status === "shared") continue;
    const agent = agents.get(item.assigneeID);
    const preview = monitor.get(state, item);
    const local = preview ? "Preview until " + new Date(preview.expiresAt).toLocaleTimeString() :
      monitor.draft(state, item) ? "Needs new preview" : "";
    let group, label, control, hint;
    if (active.has(id)) {
      group = running;
      label = run?.status === "running" ? "Running" : "Starting";
      if (run?.status === "running" && run.id) control = html`<button data-supervise="cancel" data-result="${run.id}"
        aria-label="Stop run on ${id}">Stop run</button>`;
    } else if (run?.status === "failed") {
      group = stopped;
      label = stoppedLabel(run);
      hint = local || (result ? "Previous result available" : "");
      if (run.id && !local && item.status !== "done" && state.codex.ready && canRequest(state.codex) &&
          stoppedSelection(agent, run, result, messageID => {
            roots ??= new Map(state.messages?.map(m => [m.id, m.parentID || m.id]));
            return roots.has(messageID) && roots.get(messageID) === roots.get(item.messageID);
          })) {
        control = html`<button data-supervise="recover" data-result="${run.id}" aria-haspopup="dialog"
          aria-label="Recover choices for ${id}">Recover choices…</button>`;
      }
    } else if (local || result) {
      group = saved;
      label = local || "Ready to review";
    } else continue;
    const name = run?.agentName || agent?.name;
    group.push(html`<div class="run-row" data-item="${id}">
      <a href="#item/${encodeURIComponent(id)}" data-activity-ticket="${id}">
        <span><small>${projects.get(item.projectID)} · ${id}${name ? " · " + name : ""}</small>
          <strong>${item.title}</strong></span>
        <span class="run-state"><b>${label}</b>${hint ? html`<small>${hint}</small>` : ""}</span>
      </a>${control}
    </div>`);
  }
  const other = [...stopped, ...saved];
  return html`<section class="task-activity" aria-label="Codex activity">
    <h3>Codex activity · ${running.length} of ${state.codex.taskLimit ?? 1} active${stopped.length ? " · " + stopped.length + " stopped" : ""}</h3>
    <p class="agent-muted">One request at a time. Nothing is queued or retried automatically.</p>
    ${running.length || stopped.length ? html`<p class="agent-muted">Stopping cannot undo charges. Check usage before a new preview and approval.</p>` : ""}
    ${monitor.held.size || monitor.drafts.size ? html`<p class="agent-muted">Drafts stay in this window. Checking or disconnecting the profile clears drafts and previews.</p>` : ""}
    ${running}${other.slice(0, 4)}
    ${other.length > 4 ? html`<details><summary>More tickets (${other.length - 4})</summary>${other.slice(4)}</details>` : ""}
  </section>`;
}
