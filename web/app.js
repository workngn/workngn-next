"use strict";

const $ = selector => document.querySelector(selector);
const form = $("#create");
const dialog = $('dialog[aria-labelledby="confirm-title"]');
const statuses = { backlog: "Backlog", running: "Running", review: "Needs review", accepted: "Accepted", failed: "Failed", prepared: "Prepared", interrupted: "Interrupted", cancelled: "Cancelled" };
let tickets = [];
let filter = "all";
let busy = false;
let workspaceID;
let restarted = false;

// The server prints a one-time fragment. Remove it before any navigation.
function takeConnection() {
  if (!location.hash.startsWith("#connect=")) return;
  const code = location.hash.slice("#connect=".length);
  history.replaceState(null, "", location.pathname);
  return code;
}
const ownerKey = "workngn.owner";
let owner;
// First read the workspace anonymously. A different service may be listening
// on this port after a restart, so never send it a saved owner key.
function restoreOwner() {
  try {
    const saved = JSON.parse(sessionStorage.getItem(ownerKey));
    if (saved?.workspaceID === workspaceID) return saved.key;
    sessionStorage.removeItem(ownerKey);
  } catch { /* The demo also works without session storage. */ }
}
const consent = $("#consent");
const revise = $("#revise");
const feedback = $("#feedback");
const codexOption = $("#codex-choice input");
const editing = $("#edit");
const filePath = $("#file-path");
const pickFile = $("#pick-file");
const gitOwner = window.webkit?.messageHandlers?.workngnGitCodex;
let limits;
function hasRequests() {
  return !limits || limits.canRequest(codex);
}
let projectHead;
let codex = {};
let receiptAccess = "off";
let desktopGit = false;
const jobs = new LocalJobs();
let pendingRun;
let watch;
let shownTicket, shownControls;
let navigation = 0;
let revision = 0;

function updateFileChoice() {
  $("#edit-options").hidden = !codexOption.checked;
  const enabled = codexOption.checked && (!!gitOwner || editing.checked);
  if (gitOwner) {
    $(".edit-toggle").hidden = true;
    pickFile.hidden = false;
    filePath.readOnly = true;
    filePath.placeholder = "Choose files in this checkout";
  }
  $("#file-fields").hidden = !enabled;
  filePath.required = enabled;
  filePath.disabled = !enabled;
  filePath.setCustomValidity("");
}

function accountStatus() {
  if (desktopGit && codex.enabled && (!gitOwner || !codex.unlocked)) return "Use the Mac checkout window for Codex edits.";
  if (desktopGit && !codex.enabled) return "The local brief writer works offline. No model or personal account is connected.";
  if (!codex.enabled) return "Codex is off. To connect a dedicated profile, start Workngn with -codex-bin and -codex-home.";
  if (!codex.unlocked) return "Open the private link from the server terminal. Restart Workngn for a fresh link.";
  if (!codex.ready) return codex.message || "Sign in with the local Codex profile, then check again.";
  const status = hasRequests() ? "Ready" : "Connected";
  const account = "ChatGPT " + codex.plan + " · " + status + " · Account fingerprint " + codex.account;
  return [account, limits?.sessionNote(codex)].filter(Boolean).join(". ");
}

function updateAccount() {
  $("#account").textContent = $(".account").textContent = accountStatus();
  $("#codex-choice").hidden = !codex.enabled || (desktopGit && !gitOwner);
  if (gitOwner) {
    $("#codex-choice .hint").textContent = "Propose an edit to 1–4 files. Review the committed text and confirm before sending it to OpenAI. Charges may apply.";
    $("#approve").textContent = "Continue to Mac confirmation…";
  }
  codexOption.disabled = !codex.ready || !codex.unlocked || !hasRequests();
  updateFileChoice();
  for (const button of document.querySelectorAll(".check")) {
    button.hidden = !codex.enabled || !codex.unlocked;
    button.onclick = () => request("/api/codex/check", {});
  }
}

function scopeList(paths, changed) {
  const list = element("ul", "edit-files");
  list.setAttribute("aria-label", "Selected files");
  for (const path of paths) {
    const item = element("li", "", element("code", "", path));
    if (changed) item.append(element("span", changed.has(path) ? "modified" : "",
      changed.has(path) ? "Changed" : "Unchanged"));
    list.append(item);
  }
  return list;
}

function codexActions(t) {
  const paths = coordinatedPaths(t);
  if (t.status === "running") {
    const section = element("section", "section", element("h2", "", t.edit ? "Proposing an edit" : "Writing the brief"),
      element("p", "explain", "Codex is running. Stopping cannot undo any usage or charges."));
    if (paths) section.append(scopeList(paths));
    if (t.runID && codex.unlocked) {
      section.append(action("Stop run", () => request("/api/tickets/" + t.id + "/cancel", { runID: t.runID })));
    } else if (!codex.unlocked) section.append(element("p", "explain", accountStatus()));
    return section;
  }
  if (pendingRun === t.id) return element("p", "explain", "Checking run status…");
  const section = element("section", "section", element("h2", "", paths ? "Coordinated edit · " + paths.length + " files" : t.edit ? "Single-file edit" : "Codex brief writer"),
    element("p", "explain", accountStatus()));
  if (t.edit) {
    if (paths) {
      section.append(scopeList(paths), element("p", "explain", "Base ", element("code", "", t.base)));
    } else section.append(element("p", "explain", "File ", element("code", "", t.path), " at ", element("code", "", t.base)));
    if (t.review?.stale || t.review?.closed) {
      section.append(element("p", "explain", "The original project ticket must be open and match this title and description. Check the project ticket, then refresh here."));
      return section;
    }
    if (t.base !== projectHead) {
      section.append(element("p", "explain", "The project revision changed. Create a new ticket for the current revision."));
      return section;
    }
  }
  if (pendingRun || jobs.starting.size || tickets.some(ticket => ticket.status === "running")) {
    section.append(element("p", "explain", "Wait for the current run to finish before previewing this ticket."));
  } else if (codex.ready && codex.unlocked && hasRequests()) {
    section.append(element("p", "explain", t.edit ?
      t.revisionOf ? "Preview the previous proposal and your feedback. Sending them to OpenAI requires new approval. Charges may apply." :
      "Preview locally. After approval, OpenAI receives the ticket and full text of every selected file. Charges may apply." :
      "Preview checks the model without submitting ticket text. After approval, Codex writes a Markdown brief. ChatGPT usage limits or charges may apply."),
      action("Preview request", () => request("/api/tickets/" + t.id + "/preview", {})));
  } else if (codex.unlocked) {
    section.append(action("Check Codex", () => request("/api/codex/check", {})));
  }
  return section;
}

function previewRequest(preview) {
  const t = selected();
  const expires = Date.parse(preview.expiresAt);
  if (!t || !codex.unlocked || !codex.ready || t.provider !== "codex" || t.id !== preview.ticketID || !preview.approval ||
      !preview.base || !preview.prompt || !preview.model || !preview.instructions ||
      !Number.isFinite(expires) || !preview.account || preview.account !== codex.account ||
      !preview.plan || preview.plan !== codex.plan || !preview.version || preview.version !== codex.version) {
    throw new Error("The Codex setup or ticket changed. Choose Check Codex, then preview the request again.");
  }
  if (limits && !limits.matchesCount(codex, preview)) {
    throw new Error("The session request count changed. Refresh and preview again.");
  }
  if ((gitOwner && !t.edit) || !matchingRequest(t, preview)) {
    throw new Error("The request does not match the selected files or ticket. Refresh and check the project.");
  }
  $("#edit-disclosure").hidden = !t.edit;
  $("#payload").open = !!gitOwner || !t.edit;
  if (t.edit) {
    const sources = preview.sources || [preview.source];
    const scope = sources.length === 1 ? "one full file" : "all " + sources.length + " full files";
    $("#scope").textContent = t.revisionOf ?
      t.id + " · Send the ticket, instructions, feedback and " + scope + " from " + t.revisionOf +
      " to OpenAI. The final diff compares against the original base." :
      t.id + " · Send this ticket, instructions and " + scope + " from the committed version to OpenAI. " +
      "Review for secrets first. Workngn records the proposed edit on a separate local branch.";
    $("#source-files").replaceChildren(...sources.map((file, index) => {
      const suffix = index ? "-" + (index + 1) : "";
      const heading = element("h3", "", file.path, t.revisionOf ? " · Previous proposal" : "");
      heading.id = "source-heading" + suffix;
      const text = element("pre", "", file.content);
      text.id = "source-text" + suffix;
      text.tabIndex = 0;
      text.setAttribute("aria-labelledby", heading.id);
      const block = element("section", "", heading);
      if (sources.length > 1) {
        block.append(element("p", "explain", "File " + (index + 1) + " of " + sources.length +
          " · " + new TextEncoder().encode(file.content).length + " bytes · Blob " + file.blob));
      }
      block.append(text);
      return block;
    }));
    $("#ticket-text").textContent = t.title + "\n" + t.description + (t.revisionOf ? "\n\nFeedback\n" + t.feedback : "");
  } else {
    $("#scope").textContent = t.id + " · Send only the ticket and instructions below to OpenAI for a text brief. " +
      "Workngn commits it to docs/tasks/" + t.id + ".md on a separate local branch.";
  }
  const fields = {
    Account: "ChatGPT " + preview.plan + " · " + preview.account,
    Model: preview.model + " · Codex " + preview.version,
    Base: preview.base
  };
  if (limits?.remaining(preview)) fields["Session requests"] = limits.remaining(preview) + ". " + limits.countHelp;
  if (t.revisionOf) fields["Previous commit"] = t.previousCommit;
  if (preview.source) fields.Blob = preview.source.blob;
  $("#consent dl").replaceChildren(...Object.entries(fields).flatMap(([key, value]) =>
    [element("dt", "", key), element("dd", "", value)]));
  $("#instructions").textContent = preview.instructions;
  $("#prompt").textContent = preview.prompt;
  const approve = $("#approve");
  function valid() {
    const active = Date.now() < expires;
    approve.disabled = !active;
    $("#expires").textContent = active ?
      "Approve once before " + new Date(expires).toLocaleTimeString() + " local time." :
      "This preview expired. Cancel and preview the ticket again.";
    return active;
  }
  valid();
  const timer = setTimeout(valid, Math.max(0, expires - Date.now()));
  consent.onclose = () => {
    clearTimeout(timer);
    approve.onclick = null;
    approve.disabled = true;
    for (const field of consent.querySelectorAll("pre, dl, #scope, #source-files")) field.replaceChildren();
  };
  approve.onclick = () => {
    if (!consent.open || !valid() || pendingRun || restarted || selected() !== t ||
        (limits && !limits.matchesCount(codex, preview))) return;
    consent.close();
    runCodex(t.id, preview.approval);
  };
  // A file preview can exceed the screen. Start at the disclosure, never the approval.
  $("#dismiss").autofocus = !t.edit;
  $("#consent-title").autofocus = !!t.edit;
  consent.showModal();
  if (t.edit) $("#consent-title").focus();
  consent.scrollTop = 0;
}
$("#dismiss").onclick = () => consent.close();

// The run POST can take minutes. Observe its state independently so Stop works
// both here and after a reload. Never retry a submitted approval automatically.
async function runCodex(id, approval) {
  pendingRun = id;
  render();
  observeRun();
  try {
    await api("/api/tickets/" + id + "/run", { approval, approved: true });
  } catch (error) {
    showError(error);
  } finally {
    pendingRun = undefined;
    observeRun(true);
  }
}

async function localAction(ticket, stop = false) {
  if (busy || restarted || ticket !== selected()) return;
  if (stop ? !jobs.canStop(ticket) : pendingRun || !jobs.canStart(ticket, tickets)) return;
  const pending = stop ? jobs.stopping : jobs.starting;
  const key = stop ? ticket.runID : ticket.id;
  pending.add(key);
  $("#error").hidden = true;
  render();
  $("main").focus({ preventScroll: true });
  observeRun();
  try {
    // Never attach an owner credential to a built-in job. Concurrent replies
    // can arrive in either order, so read a fresh snapshot after each one.
    await api("/api/tickets/" + ticket.id + (stop ? "/cancel" : "/run"), stop ? { runID: key } : {}, null);
  } catch (error) {
    if (!restarted) {
      $("#error").textContent = ticket.id + " · " + error.message;
      $("#error").hidden = false;
    }
  } finally {
    pending.delete(key);
    observeRun(true);
  }
}

function observeRun(final = false) {
  clearTimeout(watch);
  if (restarted || (!final && !pendingRun && !jobs.starting.size && !jobs.stopping.size && !tickets.some(t => t.status === "running"))) return;
  watch = setTimeout(() => {
    if (busy || consent.open || dialog.open || revise.open) observeRun(final);
    else request("/api/state", undefined, true);
  }, final ? 100 : 900);
}

async function nativeRequest(path, data) {
  limits ??= await import("/workspace/request-limit.js");
  const reply = await gitOwner.postMessage({
    workspaceID: workspaceID || "", path, body: data ? JSON.stringify(data) : null
  });
  const state = JSON.parse(reply.body);
  if (reply.status !== 200) {
    if (state.cancelled && path.endsWith("/select")) return null;
    throw new Error(state.error || "Could not complete the Mac request. Refresh the checkout.");
  }
  return { state, createdID: reply.createdID };
}

function pickedPaths(selection) {
  const paths = selection.paths === undefined ? [selection.path] : selection.paths;
  if (!validSelection(paths) || (selection.paths !== undefined && (paths.length < 2 || selection.path !== undefined))) {
    throw new Error("Choose 1–4 distinct tracked files in this checkout.");
  }
  return paths;
}

function fileFields(paths) {
  return paths.length === 1 ? { path: paths[0] } : { paths };
}

pickFile.onclick = async () => {
  if (!gitOwner || busy || restarted || !codexOption.checked) return;
  const page = navigation;
  ++revision;
  filePath.value = "";
  setBusy(true);
  try {
    const result = await nativeRequest("/api/tickets/select", {});
    if (!result || page !== navigation || !codexOption.checked) return;
    filePath.value = pickedPaths(result.state).join("\n");
    $("#error").hidden = true;
    filePath.focus();
  } catch (error) {
    showError(error);
  } finally {
    setBusy(false);
    observeRun();
  }
};

async function api(url, data, key = owner, verified = false) {
  let result;
  if (gitOwner && key !== null) {
    // Keep demo actions anonymous, then restore the private view without
    // attaching credentials to browser requests or reading session storage.
    if (data?.provider === "demo" || (url.endsWith("/accept") && !data?.patchDigest)) {
      const demo = await api(url, data, null);
      result = await nativeRequest("/api/state");
      result.createdID = demo.createdID;
    } else result = await nativeRequest(url, data);
  } else result = await browserRequest(url, data, key, verified);
  const state = result.state;
  if (!url.endsWith("/preview")) {
    if (!state.workspaceID || (workspaceID && workspaceID !== state.workspaceID)) {
      restarted = true;
      owner = undefined;
      codex = {};
      receiptAccess = "off";
      tickets = tickets.map(visibleTicket);
      consent.close();
      revise.close();
      dialog.close();
      updateAccount();
      render();
      throw new Error("Workngn restarted. Copy any draft and reload this tab to verify the project.");
    }
    workspaceID = state.workspaceID;
  }
  return result;
}

async function browserRequest(url, data, key, verified) {
  // A stale tab must not attach its owner header to a new server on this port.
  if (key && !verified) await api("/api/state", undefined, null);
  const headers = {};
  if (key) headers["X-Workngn-Owner"] = key;
  if (data) {
    headers["Content-Type"] = "application/json";
    headers["X-Workspace-ID"] = workspaceID;
  }
  const response = await fetch(url, {
    method: data ? "POST" : "GET", headers, body: JSON.stringify(data), redirect: "error"
  });
  const state = await response.json().catch(() => {
    throw new Error("Could not read the workspace response. Refresh before trying again.");
  });
  if (!response.ok) throw new Error(state.error || "Could not update the workspace.");
  return { state, createdID: response.headers.get("X-Ticket-ID") };
}

async function unlock(code) {
  const key = crypto.randomUUID();
  const { state } = await api("/api/codex/unlock", { code }, key, true);
  if (state.receiptAccess !== "unlocked") throw new Error("The session is still locked. Check the local server terminal.");
  owner = key;
  try {
    sessionStorage.setItem(ownerKey, JSON.stringify({ workspaceID, key }));
  } catch {
    showError(new Error("Session storage is unavailable. Reloading will lock this session."));
  }
  return state;
}

function showError(error) {
  $(".connection").textContent = "Refresh needed";
  $(".connection").classList.remove("online");
  $("#error").textContent = error.message;
  $("#error").hidden = false;
  if (location.hash === "#tickets") {
    history.replaceState(null, "", location.pathname);
    document.body.classList.remove("queue-open");
  }
  $("main").scrollTop = 0;
}

function element(tag, className, ...children) {
  const node = document.createElement(tag);
  node.className = className;
  node.append(...children);
  return node;
}

function visibleTicket(t) {
  if (t.handoff) return { id: t.id, status: t.status, handoff: true, review: t.review, title: "Manual file handoff", description: "" };
  if (receiptAccess !== "unlocked") {
    delete t.receipt;
    delete t.receiptInvalid;
  }
  if (t.edit && !codex.unlocked) {
    return { id: t.id, status: t.status, edit: true, title: "Locked edit", description: "" };
  }
  return t;
}

function selected() {
  if (location.hash === "#new") return;
  return tickets.find(t => "#" + t.id === location.hash) || tickets[0];
}

function badge(ticket) {
  return element("span", "status " + ticket.status, ticket.revisedBy ? "Revision requested" : statuses[ticket.status]);
}

function requestRevision(ticket) {
  $("#request-revision").onsubmit = async event => {
    event.preventDefault();
    const text = feedback.value.trim();
    if (!text || new TextEncoder().encode(text).length > 4096) {
      feedback.setCustomValidity("Enter feedback up to 4 KiB.");
      feedback.reportValidity();
      return;
    }
    try {
      const data = await reviewData(ticket);
      if (!revise.open || selected() !== ticket) return;
      revise.close();
      request("/api/tickets/" + ticket.id + "/revise", { ...data, feedback: text });
    } catch {
      revise.close();
      showError(new Error("Could not verify this review. Refresh and try again."));
    }
  };
  revise.showModal();
}

$("#discard-feedback").onclick = () => revise.close();
feedback.oninput = () => feedback.setCustomValidity("");
revise.onclose = () => {
  feedback.value = "";
  feedback.setCustomValidity("");
  $("#request-revision").onsubmit = null;
};

function revisionLink(id) {
  const link = element("a", "revision-link", id);
  link.href = "#" + id;
  return link;
}

function renderQueue() {
  const query = $("#search").value.trim().toLowerCase();
  const matches = tickets.filter(t => (filter === "all" || t.status === filter)
    && (t.id + " " + t.title + " " + t.description).toLowerCase().includes(query));
  $("#count").textContent = tickets.length;
  const summary = "Offline jobs · " + jobs.count(tickets) + " of " + jobs.limit + " active";
  if ($("#job-count").textContent !== summary) $("#job-count").textContent = summary;
  for (const button of document.querySelectorAll("[data-filter]")) {
    button.setAttribute("aria-pressed", button.dataset.filter === filter);
  }
  const current = selected();
  const items = matches.map(t => {
    const link = element("a", "item", element("div", "row", element("code", "", t.id), badge(t)),
      element("strong", "", t.title));
    if (t.provider === "demo" && t.agentID && t.status === "running") {
      link.append(element("span", "job-label", t.agentID + " · Offline"));
    }
    link.href = "#" + t.id;
    if (t === current) link.setAttribute("aria-current", "page");
    return link;
  });
  if (!items.length && workspaceID) {
    items.push(element("div", "empty",
      element("strong", "", tickets.length ? "No matching tickets" : "No tickets yet"),
      element("p", "", tickets.length ? "Try another search or filter." : "Create a ticket to see it here.")));
  }
  const queue = $("#queue");
  if (queue.children.length === items.length && items.every((item,i) => item.isEqualNode(queue.children[i]))) return;
  const top = queue.scrollTop;
  const focus = queue.contains(document.activeElement) && document.activeElement.hash;
  queue.replaceChildren(...items);
  if (focus) (items.find(item => item.hash === focus) || $("#queue-title")).focus({ preventScroll: true });
  queue.scrollTop = top;
}

function action(label, onClick) {
  const button = element("button", "primary", label);
  button.onclick = onClick;
  button.disabled = busy || restarted;
  return element("div", "actions", button);
}

async function reviewData(ticket) {
  const data = { commit: ticket.commit };
  if (ticket.edit) {
    const bytes = new TextEncoder().encode(ticket.patch);
    const hash = await crypto.subtle.digest("SHA-256", bytes);
    data.patchDigest = Array.from(new Uint8Array(hash), byte => byte.toString(16).padStart(2, "0")).join("");
  }
  return data;
}

async function accept(ticket) {
  const data = await reviewData(ticket);
  if (selected() === ticket) request("/api/tickets/" + ticket.id + "/accept", data);
}

function draftControl(ticket, bridge, hint, status) {
  const button = element("button", "secondary", status ? "View GitHub status…" : "Preview GitHub draft…");
  button.id = status ? "github-status" : "draft-preview";
  button.type = "button";
  button.onclick = async event => {
    if (!event.isTrusted || busy || restarted || button.disabled || selected()?.id !== ticket.id) return;
    if (location.hash !== "#" + ticket.id) history.replaceState(null, "", "#" + ticket.id);
    button.disabled = true;
    try {
      await bridge.postMessage(status ? { workspaceID, ticketID: ticket.id, action: "status" }
        : { workspaceID, ticketID: ticket.id, commit: ticket.commit });
    } catch {
      hint.textContent = "Reopen the accepted ticket in the Mac Git review window and try again.";
    } finally {
      button.disabled = false;
      if (button.isConnected && selected()?.id === ticket.id) button.focus();
    }
  };
  return button;
}

function draftPreview(ticket) {
  const bridge = desktopGit && window.webkit?.messageHandlers?.workngnDraft;
  const locked = ticket.edit && (!gitOwner || !codex.unlocked);
  const coordinated = ticket.edit && ticket.files;
  if (!bridge || ticket.status !== "accepted" || (!locked && !/^[0-9a-f]{40}$/.test(ticket.commit))) {
    return element("p", "explain", "GitHub preview is unavailable for this ticket here.");
  }
  const hint = element("p", "explain", coordinated
    ? "Confirm before contacting GitHub. Review changed files and unchanged context on your Mac. Publishing coordinated edits is disabled."
    : "View a saved pull request offline. Refresh asks before contacting GitHub and leaves the saved result unchanged.");
  hint.setAttribute("role", "status");
  const controls = element("div", "actions");
  if (!locked) controls.append(draftControl(ticket, bridge, hint, false));
  if (!coordinated) controls.append(draftControl(ticket, bridge, hint, true));
  return element("section", "draft-preview", controls, hint);
}

function publication(ticket) {
  if (ticket.edit && ticket.files && !desktopGit) {
    return element("p", "explain", "Coordinated edits can be previewed in the Mac Git window or Terminal. Publishing is disabled.");
  }
  if (desktopGit) return draftPreview(ticket);
  if (receiptAccess !== "unlocked") {
    const hint = receiptAccess === "locked" ?
      "Use the private terminal link to see saved GitHub results." :
      "To see saved GitHub results without Codex, restart Workngn with -receipts and open the private terminal link.";
    return element("p", "explain", hint);
  }
  return savedPublication(ticket);
}

function savedPublication(ticket, offline = false) {
  const r = ticket.receipt;
  if (!r && !ticket.receiptInvalid) return element("p", "explain", "No GitHub result saved for this commit.");
  const target = /^https:\/\/github\.com\/([A-Za-z0-9-]+\/[A-Za-z0-9_.-]+)\/pull\/([1-9][0-9]*)$/.exec(r?.url);
  const states = { draft: "Draft", open: "Open", closed: "Closed without merge", merged: "Merged" };
  const date = new Date(r?.updatedAt);
  if (!target || target[1] !== r.repository || /\/\.{1,2}$/.test(target[1]) ||
      r.ticketID !== ticket.id || r.commit !== ticket.commit ||
      !Object.hasOwn(states, r.state) || !Number.isFinite(date.getTime())) {
    return element("p", "explain", "The saved GitHub result could not be verified.");
  }
  const link = offline ? element("code", "", r.url) : element("a", "", r.repository + " #" + target[2] + " ↗");
  if (!offline) {
    link.href = r.url;
    link.target = "_blank";
    link.rel = "noopener noreferrer";
  }
  const saved = element("time", "", date.toLocaleString());
  saved.dateTime = r.updatedAt;
  saved.title = r.updatedAt;
  const checks = r.checks;
  const counts = ["failed", "pending", "passed", "other"]
    .filter(key => checks[key] > 0).map(key => checks[key] + " " + key);
  const summary = checks.known ? counts.join(" · ") || "No checks reported" : "Unavailable";
  const box = element("section", "publication",
    element("h3", "", "GitHub · Saved result"),
    element("div", "row", link, element("strong", "", states[r.state])),
    element("p", "", element("strong", "", "Checks "), summary));
  if (r.state === "merged") {
    box.append(element("p", "", "Merge commit ", element("code", "", r.mergeCommit)));
  }
  box.append(element("p", "explain", "Saved ", saved, " · This snapshot may be out of date."));
  return box;
}

function review(ticket, path) {
  const accepted = ticket.status === "accepted";
  const diff = element("pre", "");
  diff.tabIndex = 0;
  diff.setAttribute("aria-label", "Git diff");
  for (const line of ticket.patch.replace(/\n$/, "").split("\n")) {
    const kind = line.startsWith("@@") ? "hunk" : /^(\+\+\+ |--- )/.test(line) ? "meta"
      : line.startsWith("+") ? "add" : line.startsWith("-") ? "remove" : "meta";
    diff.append(element("span", kind, line));
  }
  const section = element("section", "section",
    element("h2", "", accepted ? "Accepted locally" : "Review changes"),
    element("p", "explain", accepted ? "Acceptance records your review. It does not merge or push the commit." :
      ticket.edit ? "Check the proposed change before accepting. No project commands were run." :
      "Check the local brief before accepting. Your checkout stays unchanged."),
    element("p", "explain", "Base ", element("code", "", ticket.base.slice(0, 8)),
      " → Commit ", element("code", "", ticket.commit.slice(0, 8))));
  const paths = coordinatedPaths(ticket);
  const changed = paths && changedFiles(paths, ticket.patch);
  if (paths) {
    if (!changed) {
      section.append(element("p", "explain", "The diff does not match the selected files. Refresh before continuing."));
      return section;
    }
    section.append(scopeList(paths, changed));
  }
  if (accepted && (!ticket.edit || codex.unlocked)) section.append(publication(ticket));
  section.append(element("div", "patch", element("code", "path", path), diff));
  if (!accepted && ticket.provider === "codex" && !codex.unlocked) {
    section.append(element("p", "explain", accountStatus()));
    return section;
  }
  if (ticket.revisedBy) {
    section.querySelector("h2").textContent = "Previous proposal";
    section.querySelector(".explain").textContent = "Compare this proposal with the linked revision. Only the latest proposal can be accepted.";
    return section;
  }
  if (!accepted) section.append(action("Accept result", () => {
    $("#confirm-text").textContent = "Mark " + ticket.id +
      " as accepted locally. This won’t merge or push the commit.";
    $("#confirm-text").append(element("code", "", ticket.commit));
    if (paths) {
      for (const name of paths) {
        $("#confirm-text").append(element("code", "", name, changed.has(name) ? " · Changed" : " · Unchanged"));
      }
    }
    $("#confirm").onclick = () => {
      dialog.close();
      accept(ticket).catch(() => showError(new Error("Could not verify the diff. Refresh before accepting.")));
    };
    dialog.showModal();
  }));
  if (ticket.edit && !accepted && hasRequests()) {
    const button = element("button", "", "Request revision");
    button.onclick = () => requestRevision(ticket);
    button.disabled = busy || restarted;
    section.querySelector(".actions").prepend(button);
  }
  return section;
}

function localRunner(ticket, path) {
  const section = element("section", "local-runner");
  const running = ticket.status === "running";
  const status = jobs.count(tickets) + " of " + jobs.limit + (jobs.limit === 1 ? " offline job active" : " offline jobs active");
  section.append(element("div", "runner", $(".terminal").cloneNode(true),
    element("div", "", element("strong", "", "Local brief writer · " + status),
      element("p", "", "Writes " + path + " on a separate local Git branch. No AI provider or charge."))));
  if (jobs.limit === 1 && desktopGit) {
    section.append(element("p", "explain", "To allow two offline jobs, close this Git window and reopen the checkout from the File menu."));
  } else if (jobs.limit === 1) {
    section.append(element("p", "explain", "To allow two built-in jobs, restart the Git review server with ",
      element("code", "", "-local-jobs 2"), ". Codex stays limited to one request."));
  }
  if (running) {
    if (jobs.canStop(ticket)) section.append(action("Stop this job", () => localAction(ticket, true)));
    else section.append(element("p", "explain", jobs.stopping.has(ticket.runID) ? "Stopping this job…" : "Checking job status…"));
  } else if (jobs.starting.has(ticket.id)) {
    section.append(element("p", "explain", "Starting this job…"));
  } else if (!pendingRun && jobs.canStart(ticket, tickets)) {
    section.append(action(ticket.status === "failed" ? "Retry demo" : "Run demo", () => localAction(ticket)));
  } else {
    section.append(element("p", "explain", "Wait for a job to finish. Nothing is queued."));
  }
  return section;
}

async function selectLinkedFile(ticket) {
  if (busy || restarted || selected() !== ticket) return;
  const page = navigation;
  const path = "/api/tickets/" + ticket.id;
  ++revision;
  setBusy(true);
  let selection;
  try {
    const result = await nativeRequest(path + "/select", {});
    if (result) selection = pickedPaths(result.state);
  } catch (error) {
    showError(error);
  } finally {
    setBusy(false);
    observeRun();
  }
  if (selection && navigation === page && selected() === ticket) {
    await request(path + "/edit", fileFields(selection));
  }
  if (navigation === page && selected() === ticket) $("#review-edit")?.focus();
}

function linkedEdit(ticket) {
  const link = ticket.review;
  if (!link || link.ticketID !== ticket.id || link.handoff || link.edit || !desktopGit || (!gitOwner && !fileBridge)) return "";
  const panel = element("section", "section", element("h2", "", "Supervised edit"));
  let guidance = "";
  if (link.closed || link.stale) {
    guidance = "To switch, the original project ticket must be open and match this review. Check the project ticket and refresh here.";
  } else if (!codex.enabled || !gitOwner) {
    guidance = "To use Codex instead, leave this review unstarted. Save drafts, close the Git window, then use File → Open Git Checkout… and select Connect Codex for this checkout. Reopen this same review after connecting.";
  } else if (!codex.unlocked || !codex.ready || !hasRequests()) {
    guidance = accountStatus();
  } else if (pendingRun || jobs.starting.size || tickets.some(t => t.status === "running")) {
    guidance = "Wait for the active job to finish before choosing files.";
  }
  if (guidance) panel.append(element("p", "explain", guidance));
  else {
    const choose = action("Choose files for Codex…", () => selectLinkedFile(ticket));
    choose.firstChild.id = "review-edit";
    panel.append(element("p", "explain", "Choose 1–4 tracked files, then review the switch on your Mac. Confirming reserves this Git review for Codex permanently. Sending any file to OpenAI requires a separate preview and approval. Charges may apply."), choose);
  }
  return panel;
}

function projectLinks(ticket) {
  const review = ticket.review;
  if (!review || review.ticketID !== ticket.id) return "";
  const item = element("a", "revision-link", "Project ticket " + review.itemID);
  item.id = "review-item";
  item.href = "/workspace/#item/" + encodeURIComponent(review.itemID) + (review.edit ? "/review" : "");
  const box = element("section", "revisions", item);
  if (review.threadID) {
    const thread = element("a", "revision-link", review.replyID ? "View shared reply" : "Original thread");
    thread.id = "review-thread";
    thread.href = "/workspace/#thread/" + encodeURIComponent(review.threadID) +
      (review.replyID ? "/" + encodeURIComponent(review.replyID) + "/review" : "");
    box.append(" · ", thread);
  }
  if (review.stale) box.append(element("p", "", "The project ticket changed. This review uses the earlier text."));
  else if (review.edit && review.summary && !review.replyID && ticket.status === "accepted" &&
           ticket.edit && ticket.commit && ticket.patch && desktopGit && gitOwner && codex.unlocked &&
           (!ticket.files || changedFiles(coordinatedPaths(ticket), ticket.patch))) {
    const share = action("Share in thread…", async () => {
      try {
        const data = await reviewData(ticket);
        if (selected() !== ticket) return;
        await request("/api/tickets/" + ticket.id + "/share", { ...data, approved: true, summary: review.summary });
      } catch {
        showError(new Error("Could not verify this review. Refresh and try again."));
      }
    });
    share.firstChild.id = "review-edit-share";
    box.append(element("p", "explain", "Only this reply will appear in the original thread. Anyone with workspace access can read it."),
      element("p", "", review.summary), share);
  } else if (review.summary && !review.edit && !review.handoff && !review.replyID) {
    box.append(element("p", "", "Open the project ticket to preview a reply for the original thread."));
  }
  return box;
}

function renderTicket(t) {
  const article = $("#ticket");
  if (t.handoff) {
    article.replaceChildren(element("div", "ticket-meta", element("code", "", t.id), badge(t)),
      element("h1", "", t.title), projectLinks(t), filePanel(t));
    return;
  }
  if (t.edit && !codex.unlocked) {
    article.replaceChildren(element("div", "ticket-meta", element("code", "", t.id), badge(t)),
      element("h1", "", "Locked edit"), element("p", "explain", accountStatus()));
    if (t.status === "accepted" && desktopGit && window.webkit?.messageHandlers?.workngnDraft) article.append(draftPreview(t));
    return;
  }
  const paths = coordinatedPaths(t);
  if (t.files !== undefined && !paths) {
    article.replaceChildren(element("p", "explain", "The file selection could not be verified. Refresh before continuing."));
    return;
  }
  const path = t.edit ? (paths ? paths.length + " selected files" : t.path) : "docs/tasks/" + t.id + ".md";
  article.replaceChildren(element("div", "ticket-meta", element("code", "", t.id), badge(t),
    element("span", "demo", t.provider === "codex" ? "Codex" : "Offline demo")), element("h1", "", t.title));
  if (t.review) article.append(projectLinks(t));
  if (t.provider === "demo" && t.agentID && t.runID && t.base) {
    article.append(element("dl", "job-details",
      element("dt", "", "Local agent"), element("dd", "", t.agentID),
      element("dt", "", "Run ID"), element("dd", "", element("code", "", t.runID)),
      element("dt", "", "Git base"), element("dd", "", element("code", "", t.base))));
  }
  if (t.edit && limits?.sessionNote(codex) && ["running", "review", "accepted"].includes(t.status)) {
    article.append(element("p", "explain", limits.sessionNote(codex)));
  }
  if (t.description) article.append(element("p", "description", t.description));
  if (t.revisionOf || t.revisedBy) {
    const links = element("section", "revisions");
    if (t.revisionOf) links.append(element("strong", "", "Feedback on ", revisionLink(t.revisionOf)),
      element("p", "", t.feedback));
    if (t.revisedBy) links.append(element("p", "", "Continue with ", revisionLink(t.revisedBy)));
    article.append(links);
  }
  if (t.status === "review" || t.status === "accepted") {
    if (t.edit && (!path || !t.patch || !t.commit || !t.base)) {
      article.append(element("p", "explain", "The edit could not be verified. Check the Git history and refresh."));
      return;
    }
    article.append(review(t, path));
  } else if (t.provider === "codex") {
    article.append(codexActions(t));
  } else if (t.provider === "demo") {
    article.append(localRunner(t, path));
    if (!restarted && t.status === "backlog" && !jobs.starting.has(t.id)) {
      article.append(linkedEdit(t));
      if (fileBridge) article.append(filePanel(t));
    }
  }
  if (t.log) {
    const hashes = t.commit ? "\n\nBase    " + t.base + "\nCommit  " + t.commit : "";
    const log = element("details", "run-log", element("summary", "", "Run log"), element("pre", "", t.log + hashes));
    log.open = t.status === "failed";
    article.append(log);
  }
}

function render(watching = false) {
  document.body.classList.toggle("queue-open", location.hash === "#tickets");
  renderQueue();
  const ticket = selected();
  form.hidden = !workspaceID || !!ticket;
  $("#ticket").hidden = !ticket;
  const controls = JSON.stringify([codex, receiptAccess, restarted,
    ticket && !["review", "accepted"].includes(ticket.status) &&
      [projectHead, pendingRun, jobs.limit, jobs.count(tickets), jobs.starting.has(ticket.id),
        jobs.stopping.has(ticket.runID), tickets.some(t => t.status === "running")]]);
  if (watching && ticket === shownTicket && shownControls === controls) return;
  const sameRun = ticket && ticket.id === shownTicket?.id && ticket.runID === shownTicket?.runID;
  clearTimeout(previewTimeout);
  shownTicket = ticket;
  shownControls = controls;
  if (!ticket) $("#ticket").replaceChildren();
  else {
    const main = $("main");
    const top = main.scrollTop;
    const focused = $("#ticket").contains(document.activeElement) && document.activeElement.textContent;
    const openLog = sameRun && $("#ticket .run-log")?.open;
    renderTicket(ticket);
    if (openLog && $("#ticket .run-log")) $("#ticket .run-log").open = true;
    if (focused) {
      const same = [...$("#ticket").querySelectorAll("button, summary")].find(node => node.textContent === focused);
      (same || main).focus({ preventScroll: true });
    }
    main.scrollTop = top;
  }
}

function setBusy(value) {
  busy = value;
  $("#refresh").disabled = busy;
  pickFile.disabled = busy || restarted || !codex.ready || !hasRequests();
  $("#submit").disabled = busy || restarted || !workspaceID || (codexOption.checked && (codexOption.disabled || (gitOwner && !filePath.value)));
  for (const check of document.querySelectorAll(".check")) check.disabled = busy || restarted;
  for (const button of document.querySelectorAll("#ticket button")) button.disabled = busy || restarted;
}

async function request(url, data, watching = false, code) {
  if (busy || (data && restarted)) return;
  const current = ++revision;
  const page = navigation;
  const firstLoad = !workspaceID;
  const creating = url === "/api/tickets";
  const connection = $(".connection");
  if (!watching) {
    setBusy(true);
    $("#error").hidden = true;
    connection.textContent = "Updating…";
  }
  if (creating) {
    $("#title").readOnly = $("#description").readOnly = true;
    $("fieldset").disabled = true;
  }
  try {
    const result = await api(url, data);
    if (current !== revision) return;
    let state = result.state;
    if (url.endsWith("/preview")) {
      connection.textContent = gitOwner ? "Git review · Codex" : "Local workspace";
      if (page === navigation) previewRequest(state);
      return;
    }
    if (!state.desktop && code && state.receiptAccess === "locked") {
      try {
        state = await unlock(code);
      } catch (error) {
        showError(error);
      }
    }
    if (!state.desktop && !code && firstLoad && state.receiptAccess === "locked") {
      owner = restoreOwner();
      if (owner) state = (await api("/api/state", undefined, owner, true)).state;
    }
    const prior = selected();
    jobs.configure(state.localJobLimit);
    desktopGit = state.desktop === true;
    fileBridge = desktopGit && state.desktopHandoff === true && window.webkit?.messageHandlers?.workngnHandoff;
    receiptAccess = state.receiptAccess;
    codex = state.codex || {};
    updateAccount();
    connection.textContent = gitOwner ? "Git review · Codex" : desktopGit ? "Offline Git review" : "Local workspace";
    connection.classList.add("online");
    projectHead = state.project.head;
    $("#project").textContent = state.project.name;
    $(".branch").hidden = false;
    $("#branch-name").textContent = state.project.branch || "Detached HEAD";
    $("#head").textContent = state.project.head.slice(0, 8);
    $("#providers").hidden = desktopGit;
    $("#providers").replaceChildren(...state.providers.filter(p => p.id !== "demo").map(p =>
      element("li", "", p.name, element("span", p.available ? "found" : "", p.available ? "On PATH" : "Off PATH"))));
    tickets = (state.tickets || []).map(visibleTicket).reverse();
    // Keep the actual diff, its selection and its action closures together
    // while unrelated jobs move between running, stopped and review.
    if (watching && prior && JSON.stringify(prior) === JSON.stringify(selected())) {
      tickets[tickets.indexOf(selected())] = prior;
    }
    if (creating) {
      form.reset();
      draftChanged();
    }
    if (creating || url.endsWith("/revise")) {
      filter = "all";
      $("#search").value = "";
      location.hash = result.createdID || tickets[0].id;
      $("#queue").scrollTop = 0;
    }
    render(watching);
    if (data && page === navigation) {
      $("main").scrollTop = 0;
      $("main").focus();
    }
  } catch (error) {
    if (current !== revision) return;
    if (gitOwner && creating && data.provider === "codex") filePath.value = "";
    showError(error);
  } finally {
    if (current === revision) {
      $("#loading").hidden = true;
      $("fieldset").disabled = false;
      $("#title").readOnly = $("#description").readOnly = false;
      setBusy(false);
      observeRun();
    }
  }
}

function draftChanged() {
  if (!codexOption.checked) editing.checked = false;
  updateFileChoice();
  $("#example").hidden = !!($("#title").value || $("#description").value);
  $("#title").setCustomValidity("");
  setBusy(busy);
}

form.oninput = draftChanged;
window.onbeforeunload = event => {
  if ($("#title").value || $("#description").value || filePath.value) {
    event.preventDefault();
    event.returnValue = true;
  }
};
$("#example").onclick = () => {
  $("#title").value = "Improve the first-run experience";
  $("#description").value = "Help new teammates open a project and create their first ticket.\n\nCheck the flow on desktop and mobile with an empty queue.";
  draftChanged();
  $("#title").focus();
};
form.onsubmit = event => {
  event.preventDefault();
  const title = $("#title").value.trim();
  if (!title || [...title].length > 300) {
    $("#title").setCustomValidity("Enter a title between 1 and 300 characters.");
    $("#title").reportValidity();
    return;
  }
  if (codexOption.checked && (codexOption.disabled || (gitOwner && !filePath.value))) return;
  const data = { title, description: $("#description").value, provider: form.elements.provider.value };
  if (codexOption.checked && (gitOwner || editing.checked)) {
    const paths = filePath.value.split("\n");
    if (!validSelection(paths)) {
      filePath.setCustomValidity("Enter 1–4 distinct source paths, one per line, without spaces or blank lines.");
      filePath.reportValidity();
      return;
    }
    Object.assign(data, fileFields(paths));
  }
  request("/api/tickets", data);
};
$("#cancel").onclick = () => dialog.close();
dialog.onclose = () => {
  $("#confirm-text").replaceChildren();
  $("#confirm").onclick = null;
};
$("#search").oninput = renderQueue;
for (const button of document.querySelectorAll("[data-filter]")) {
  button.onclick = () => {
    filter = button.dataset.filter;
    renderQueue();
  };
}
document.onkeydown = event => {
  if (event.key !== "/" || event.target.matches("input,textarea") || dialog.open || consent.open || revise.open ||
      event.metaKey || event.ctrlKey || event.altKey || !$("#search").offsetWidth) return;
  event.preventDefault();
  $("#search").focus();
};
window.onhashchange = () => {
  navigation++;
  dialog.close();
  consent.close();
  revise.close();
  const code = takeConnection();
  if (code) {
    if (busy) showError(new Error("Wait for the current operation, then reopen the private link."));
    else request("/api/state", undefined, false, code);
  }
  render();
  $("main").scrollTop = 0;
  if (location.hash === "#tickets") $("#queue-title").focus();
  else if (!form.hidden) $("#title").focus();
  else $("main").focus();
};
$("#refresh").onclick = () => request("/api/state");
request("/api/state", undefined, false, takeConnection());
