import { desktopHandlers, ownerResponse } from "./desktop.js";

// Bind every field to the local selection, including message order. Match Go's
// compact JSON encoding to reject extra and duplicate fields before approval.
export function validatePreview(preview, { item, agent, messages, feedback, previous }) {
  const expected = {
    TicketID: item.id, Title: item.title, Description: item.description,
    AgentID: agent.id, AgentName: agent.name, AgentRole: agent.role, Instructions: agent.instructions,
    Messages: messages.map(m => ({ ID: m.id, Body: m.body })),
    Feedback: feedback, PreviousResult: previous?.text || "",
  };
  const wire = JSON.stringify(expected).replace(/[<>&\u2028\u2029]/g, char =>
    "\\u" + char.charCodeAt(0).toString(16).padStart(4, "0"));
  const metadata = ["approval", "instructions", "account", "model", "version", "plan"];
  if (item.assigneeID !== agent.id || agent.provider !== "codex" || preview.prompt !== wire ||
      metadata.some(key => typeof preview[key] !== "string" || !preview[key].trim()) ||
      !(Date.parse(preview.expiresAt) > Date.now())) {
    throw new Error("Cannot verify this request. Refresh the ticket and preview it again.");
  }
  return expected;
}

export async function digest(text) {
  const bytes = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return Array.from(new Uint8Array(bytes), n => n.toString(16).padStart(2, "0")).join("");
}

export function personalSession(onRestart = () => {}) {
  const desktop = desktopHandlers();
  const storageKey = "workngn.personal.owner";
  let workspaceID, owner, connection, stale;
  function takeConnection() {
    if (!location.hash.startsWith("#connect=")) return false;
    if (!desktop) connection = location.hash.slice("#connect=".length);
    history.replaceState(null, "", location.pathname);
    return true;
  }
  takeConnection();

  async function send(path, payload, key) {
    const headers = {};
    if (payload) {
      headers["Content-Type"] = "application/json";
      headers["X-Workspace-ID"] = workspaceID;
    }
    if (key) headers["X-Workngn-Owner"] = key;
    // The revision probe remains anonymous. An opted-in WebView sends
    // workspace requests through the parent without handling an owner key.
    const response = desktop?.owner && path !== "/api/workspace?changes"
      ? await ownerResponse(desktop.owner, path, payload, workspaceID)
      : await fetch(path, {
        method: payload ? "POST" : "GET", redirect: "error", cache: "no-store",
        headers, body: JSON.stringify(payload),
      });
    const next = await response.json();
    if (!response.ok) throw new Error(next.error || "Workngn could not save this change.");
    if (!next.workspaceID || (workspaceID && next.workspaceID !== workspaceID)) {
      owner = undefined;
      onRestart();
      stale = new Error("Workngn restarted. Copy your drafts, then reload to reopen the workspace.");
      stale.name = "WorkspaceChanged";
      throw stale;
    }
    workspaceID = next.workspaceID;
    return { next, createdID: response.headers.get("X-Created-ID") };
  }

  async function open() {
    if (desktop) return send("/api/workspace");
    const anonymous = await send("/api/workspace");
    if (!anonymous.next.codex?.enabled || anonymous.next.codex.desktop || anonymous.next.reviewAvailable) {
      connection = undefined;
      return anonymous;
    }
    if (connection) {
      const key = crypto.randomUUID();
      const code = connection;
      connection = undefined;
      const result = await send("/api/codex/unlock", { code }, key);
      if (!result.next.codex?.unlocked) throw new Error("Open a fresh private link from your server terminal.");
      owner = key;
      try {
        sessionStorage.setItem(storageKey, JSON.stringify({ workspaceID, key }));
      } catch { /* Reloading without session storage locks this session. */ }
      return result;
    }
    try {
      const saved = JSON.parse(sessionStorage.getItem(storageKey));
      if (saved?.workspaceID === workspaceID) owner = saved.key;
      else sessionStorage.removeItem(storageKey);
    } catch { /* Session storage is optional. */ }
    return owner ? send("/api/workspace", undefined, owner) : anonymous;
  }

  async function exchange(path, payload) {
    if (stale) throw stale;
    if (!workspaceID || (connection && !payload)) return open();
    // A different process may now be listening on this local port.
    if (owner) await send("/api/workspace");
    if (stale) throw stale;
    return send(path, payload, owner);
  }
  async function changes(revision, canApply = () => true) {
    if (stale) throw stale;
    if (!workspaceID || connection) return;
    // Probe without the owner key. Never unlock or consume a pending link here.
    const { next } = await send("/api/workspace?changes");
    if (!Number.isSafeInteger(next.revision)) throw new Error("Missing workspace revision.");
    if (stale || connection || next.revision === revision || !canApply()) return;
    const snapshot = await send("/api/workspace", undefined, owner);
    return { revision: next.revision, next: snapshot.next };
  }
  return { exchange, takeConnection, changes };
}
