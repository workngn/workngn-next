// The Mac app installs these handlers on its own main-frame WebView. The
// native side checks the process, origin, workspace and permitted routes.
export function desktopHandlers(win = globalThis.window) {
  if (!win || win.top !== win) return null;
  const url = win.location;
  if (url.protocol !== "http:" || url.hostname !== "127.0.0.1" || !url.port || url.pathname !== "/") return null;
  const handlers = win.webkit?.messageHandlers;
  if (typeof handlers?.workngnSetup?.postMessage !== "function") return null;
  const team = typeof handlers.workngnTeam?.postMessage === "function" ? handlers.workngnTeam : undefined;
  const copy = typeof handlers.workngnCopyTicket?.postMessage === "function" ? handlers.workngnCopyTicket : undefined;
  return { copy, setup: handlers.workngnSetup, owner: handlers.workngnOwner, team };
}

export async function ownerResponse(owner, path, payload, workspaceID = "") {
  try {
    const reply = await owner.postMessage({
      path, body: payload ? JSON.stringify(payload) : null, workspaceID,
    });
    if (!Number.isInteger(reply.status) || typeof reply.body !== "string" || typeof reply.createdID !== "string") {
      throw new Error();
    }
    return new Response(reply.body, {
      status: reply.status, headers: { "X-Created-ID": reply.createdID },
    });
  } catch {
    // Do not expose native error details or retry a possibly completed operation.
    throw new Error("Cannot reach the Mac app. Refresh and check the result before retrying.");
  }
}

export function hasDrafts({ drafts, busy, pending, editing, assignment, results }) {
  return Boolean(busy || pending || editing || assignment || [...drafts.values()].some(Boolean) ||
    results?.some(result => result.status === "running"));
}
