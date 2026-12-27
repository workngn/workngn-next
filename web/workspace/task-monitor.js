import { matchesCount, validCount } from "./request-limit.js";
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
      this.discard(id);
      onExpire();
    }, Date.parse(preview.expiresAt) - Date.now());
  }

  get(state, item) {
    const codex = state.codex;
    if (!codex?.unlocked || !codex.ready || state.reviewAvailable) this.clear();
    const saved = this.held.get(item.id);
    if (!saved) return;
    const { preview, selection, context } = saved;
    const current = Date.parse(preview.expiresAt) > Date.now() && context === this.context(state, item);
    if (current && matchesCount(codex, preview)) return preview;
    this.discard(item.id);
    // A dispatch invalidates approval for every held preview in a capped session.
    // Preserve the user's choices separately, without the prompt or approval.
    if (current && selection && validCount(codex) && validCount(preview) &&
        codex.requestLimit === preview.requestLimit && codex.remainingRequests < preview.remainingRequests) {
      this.drafts.set(item.id, { selection, context, limit: codex.requestLimit });
    }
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

export function taskActivity(state) {
  if (state.reviewAvailable || !state.codex?.unlocked) return "";
  const active = monitor.active(state);
  const limit = state.codex.taskLimit ?? 1;
  const latest = new Map(state.taskResults?.map(result => [result.itemID, result]));
  const rows = [];
  for (const item of state.items) {
    const preview = monitor.get(state, item);
    const result = latest.get(item.id);
    let label;
    if (active.has(item.id)) label = result?.status === "running" ? "Running · Open to stop" : "Starting";
    else if (preview) label = "Preview until " + new Date(preview.expiresAt).toLocaleTimeString();
    else if (monitor.draft(state, item)) label = "Needs new preview";
    else if (result?.status === "failed") label = "Stopped · View details";
    else if (result?.status === "review") label = "Ready to review";
    else continue;
    rows.push(html`<a class="agent-ticket" href="#item/${encodeURIComponent(item.id)}">
      <span class="agent-muted">${item.id}</span><span>${item.title}</span><span>${label}</span></a>`);
  }
  return html`<section class="task-activity" aria-label="Codex activity">
    <h3>Codex activity · ${active.size} of ${limit} active</h3>
    <p class="agent-muted">One request at a time. Nothing is queued or retried automatically.</p>
    ${monitor.held.size ? html`<p class="agent-muted">Previews stay in this window until they expire. Checking or disconnecting the profile clears them.</p>` : ""}
    ${rows}
  </section>`;
}
