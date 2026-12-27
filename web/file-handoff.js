"use strict";

// Only the native checkout window can select a path or confirm a change.
// Never fall back to HTTP. Keep file contents out of the queue and storage.
let fileBridge;
let previewTimeout;

function filePanel(ticket) {
  const panel = element("section", "file-handoff");
  const ticketID = ticket.id;
  const session = workspaceID;
  const page = navigation;
  const active = () => panel.isConnected && !restarted && session === workspaceID &&
    navigation === page && selected()?.id === ticketID;
  function heading(text) {
    const h = element("h2", "", text);
    h.tabIndex = -1;
    h.id = "handoff-heading";
    panel.setAttribute("aria-labelledby", h.id);
    panel.replaceChildren(h);
  }
  function note(text) { panel.append(element("p", "explain", text)); }
  function block(id, label, text) {
    const pre = element("pre", "", text);
    pre.id = "handoff-" + id;
    pre.tabIndex = 0;
    pre.setAttribute("aria-label", label);
    panel.append(element("h3", "", label), pre);
  }
  function control(id, label, click, primary = false) {
    const button = element("button", primary ? "primary" : "", label);
    button.id = "handoff-" + id;
    button.type = "button";
    button.onclick = click;
    panel.append(button);
  }
  function start() {
    heading("Use your own tool");
    note("Instead of running the demo, preview a private copy of one committed file. Choose a non-sensitive .go, .js, .ts, .tsx or .css file up to 32 KiB. Staged and unsaved changes stay in your checkout.");
    control("select", "Choose a tracked file…", () => send("select"));
  }
  function preview(data) {
    const deadline = Date.parse(data.expiresAt);
    if (!data.approval || !Number.isFinite(deadline) || typeof data.content !== "string") throw Error();
    heading("Preview file handoff");
    panel.parentElement.querySelector(".local-runner").hidden = true;
    note("Check the entire task and committed file for secrets. Preparing saves an unencrypted copy and reserves this ticket for manual work. No tool starts or receives data automatically.");
    details(data);
    block("content", "Committed file", data.content);
    note("Preview expires at " + new Date(deadline).toLocaleTimeString() + ".");
    function dismiss(expired) {
      const focus = panel.contains(document.activeElement) || !expired;
      clearTimeout(previewTimeout);
      panel.parentElement.querySelector(".local-runner").hidden = false;
      start();
      if (expired) note("Preview expired. Choose the file again.");
      if (focus) $("#handoff-select").focus();
    }
    control("dismiss", "Go back", () => dismiss(false));
    control("prepare", "Prepare copy…", async () => {
      if (Date.now() < deadline) await send("prepare", { approval: data.approval, approved: true });
      if (active() && panel.querySelector("#handoff-prepare") && Date.now() >= deadline) dismiss(true);
    }, true);
    previewTimeout = setTimeout(() => {
      if (!active() || !panel.querySelector("#handoff-prepare")) return;
      if (!busy) dismiss(true);
    }, Math.max(0, deadline - Date.now()));
  }
  function details(data) {
    block("folder", "Copy folder", data.dir + "/files");
    block("path", "File in this folder", data.path);
    block("base", "Base commit", data.base);
    block("task", "Exact task", data.task);
  }
  function saved(data) {
    heading(({ prepared: "Copy prepared", review: "Review manual change", accepted: "Accepted locally",
      cancelled: "Handoff cancelled", interrupted: "Handoff interrupted" })[data.status]);
    if (["prepared", "review"].includes(data.status)) {
      note("Open only the copy folder in your editor or terminal. Read TASK.txt and edit only the copied file. The folder does not sandbox your tool. Check its permissions, account and costs yourself.");
      note("Review creates a commit on a separate local branch. Your working files stay in place. Workngn cannot verify who made the edit.");
    } else if (data.status === "accepted") {
      note("Local acceptance does not merge or publish the change.");
      panel.append(savedPublication({ ...data, id: ticketID }, true));
    } else {
      note("This ticket is closed. Inspect any partial files before starting another ticket. Existing copies and branches remain on this Mac.");
    }
    details(data);
    if (data.patch) {
      block("commit", "Review commit", data.commit);
      block("patch", "Exact diff", data.patch);
    }
    const review = data.review;
    if (data.status === "accepted" && review?.handoff && review.ticketID === ticketID &&
        review.summary && !review.stale && !review.replyID) {
      note("The original thread will receive only the reply below. Anyone with workspace access can read it.");
      block("summary", "Reply to original thread", review.summary);
      control("share", "Share in thread…", () => send("share", {
        approved: true, commit: data.commit, patchDigest: data.patchDigest, summary: review.summary
      }));
    }
    if (["prepared", "review"].includes(data.status)) {
      control("cancel", "Cancel handoff…", () => send("cancel", { approved: true }));
      control("review", data.patch ? "Review again…" : "Review changes…", () => send("review"), !data.patch);
      if (data.status === "review" && data.patch) {
        control("accept", "Accept commit…", () => send("accept", {
          approved: true, commit: data.commit, patchDigest: data.patchDigest
        }), true);
      }
    }
  }
  async function call(action, fields = {}) {
    const body = JSON.stringify({ action, ...fields });
    const reply = await fileBridge.postMessage({ workspaceID: session, ticketID, body });
    const data = JSON.parse(reply.body);
    if (reply.status === 409 && data.cancelled) return null;
    if (reply.status !== 200) throw new Error(data.error || "Refresh the ticket and try again.");
    if (action !== "select" && (data.workspaceID !== session || data.ticketID !== ticketID)) throw Error();
    return data;
  }
  async function send(action, fields) {
    if (!active() || busy) return;
    const opening = action === "read";
    const focus = document.activeElement;
    ++revision; // Discard an older background snapshot.
    setBusy(true);
    try {
      let data = await call(action, fields);
      if (action === "select" && data && active()) {
        const path = data.path;
        data = await call("preview", { path });
        if (data?.status !== "preview" || data.path !== path) throw Error();
      }
      if (!active()) return;
      if (!data) return;
      clearTimeout(previewTimeout);
      if (action === "select") preview(data);
      else {
        if (["review", "accepted"].includes(data.status)) {
          const digest = await reviewData({ edit: true, patch: data.patch, commit: data.commit });
          if (!active()) return;
          if (!data.patch || !data.commit || data.patchDigest !== digest.patchDigest) throw Error();
        }
        saved(data);
        const index = tickets.findIndex(t => t.id === ticketID);
        tickets[index] = visibleTicket({ id: ticketID, status: data.status, handoff: true, review: data.review });
        renderQueue();
        const article = $("#ticket");
        article.replaceChildren(element("div", "ticket-meta", element("code", "", ticketID), badge(tickets[index])),
          element("h1", "", data.title), projectLinks(tickets[index]), panel);
      }
      if (action === "share") $("#review-thread")?.focus();
      else if (!opening || document.activeElement === $("main") || document.activeElement === document.body) panel.firstChild.focus();
    } catch (error) {
      if (active()) {
        clearTimeout(previewTimeout);
        heading("Check this handoff");
        note(error.message || "The handoff could not be verified. Refresh the ticket before continuing.");
        control("reload", "Refresh ticket", () => request("/api/state"));
        panel.firstChild.focus();
      }
    } finally {
      setBusy(false);
      if (active()) {
        if (focus.isConnected && panel.contains(focus)) focus.focus();
        observeRun();
      } else if (!restarted) request("/api/state");
    }
  }
  if (!ticket.handoff) start();
  else if (!fileBridge || restarted) {
    heading("Private file handoff");
    note("Open this checkout in the Mac app to view the handoff.");
  } else if (ticket.status === "running") heading("Updating handoff…");
  else {
    heading("Opening handoff…");
    queueMicrotask(() => send("read"));
  }
  return panel;
}
