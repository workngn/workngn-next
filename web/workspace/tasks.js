import { canRequest as hasRequests, remaining, matchesCount, sessionNote, countHelp } from "./request-limit.js";
import { monitor } from "./task-monitor.js";
import { desktopHandlers } from "./desktop.js";
import { digest, validatePreview } from "./task-request.js";
import { html, icon } from "./ui.js";

const labels = {
  running: "Running", review: "Ready to review", failed: "Run stopped",
  accepted: "Accepted", shared: "Shared in thread",
};
export function taskPending() { return Boolean(monitor.pending.size || monitor.held.size || monitor.drafts.size); }

function account(codex) {
  if (codex?.desktop && !desktopHandlers()) return "Open Workngn on your Mac to manage Codex. This browser cannot use the Mac app’s connection.";
  if (desktopHandlers() && !codex?.ready) {
    return codex?.enabled ? "Check the Codex connection in Agents." :
      "Offline mode. To connect Codex, open Agents and choose Set up Codex.";
  }
  if (!codex?.enabled) return "Codex is off. Start Workngn in a terminal with a dedicated -codex-bin and -codex-home to connect.";
  if (!codex.unlocked) return "Open the private link from your server terminal. Restart Workngn for a fresh link.";
  if (!codex.ready) return "Check your dedicated profile. Use -codex-login in a terminal to sign in with ChatGPT.";
  return "Ready · Approval required for each request.";
}

function task(state, item) {
  const agent = state.agents.find(a => a.id === item.assigneeID && a.provider === "codex");
  const entries = (state.taskResults ?? []).filter(r => r.itemID === item.id);
  const latest = entries.at(-1);
  const result = entries.findLast(r => r.text && r.status !== "failed");
  return { agent, entries, latest, result };
}

function resultText(result) {
  return html`<h4>${result.agentName} · ${labels[result.status]}</h4>
    <div class="check-text" dir="auto">${result.text}</div>`;
}

export function taskPanel(state, item, source) {
  const { agent, entries, latest, result } = task(state, item);
  if (state.reviewAvailable || (!agent && !latest)) return "";
  const owner = state.codex?.unlocked;
  const ready = owner && state.codex.ready && hasRequests(state.codex);
  const active = latest?.status === "running";
  const earlier = entries.filter(r => r.text && r !== result);
  const canRequest = agent && item.status !== "done" && !["accepted", "shared"].includes(result?.status);
  const running = active || monitor.pending.has(item.id);
  const other = [...monitor.active(state)].find(id => id !== item.id);
  const saved = monitor.get(state, item);
  const draft = monitor.draft(state, item);
  const check = monitor.drafts.size ? "Check and clear drafts and previews" :
    monitor.held.size ? "Check and clear previews" : "Check connection";
  return html`<section class="checklist task" aria-labelledby="task-title" data-item="${item.id}">
    <header><span class="check-icon">${icon("agent")}</span>
      <div><h3 id="task-title" tabindex="-1">Codex · Text task</h3>
        <small>${latest ? labels[latest.status] : "Assigned to " + agent.name}</small>
      </div>
    </header>
    ${owner && sessionNote(state.codex) ? html`<p>${sessionNote(state.codex)}</p>` : ""}
    ${!owner || (!draft && canRequest && !running && !other && hasRequests(state.codex)) ? html`<p>${account(state.codex)}</p>` : ""}
    ${!owner ? "" : html`
      ${running ? html`<p role="status">Waiting for Codex. Stopping cannot undo usage or charges.</p>` : ""}
      ${other ? html`<p>This profile is busy on <a class="back" href="#item/${encodeURIComponent(other)}">${other}</a>. Nothing is queued. Return here after it stops.</p>` : ""}
      ${saved ? html`<p>Preview kept in this window until ${new Date(saved.expiresAt).toLocaleTimeString()}. This preview has not been approved.</p>` : ""}
      ${draft ? html`<p><strong>Needs new preview.</strong> The request count changed. Reopen your draft to check the details.</p>` : ""}
      ${latest?.log ? html`<small>${latest.log}</small>` : ""}
      ${result ? resultText(result) : ""}
      ${earlier.length ? html`<details><summary>Earlier drafts (${earlier.length})</summary>
        ${earlier.map(resultText)}</details>` : ""}
      ${!running && result?.status === "review" ? html`<small>Accepting saves this result locally. Sharing is a separate step.</small>` : ""}
      ${result?.status === "accepted" && source ? html`<small>Sharing posts the full result as a reply from you. Anyone with local workspace access can read it.</small>` : ""}
      ${!result && !draft && canRequest && !running && ready ? html`<small>Preview the ticket, agent instructions and optional messages before sending anything to OpenAI.</small>` : ""}
      <div class="check-actions">
        ${active ? html`<button data-task="cancel" data-result="${latest.id}">Stop run</button>` : ""}
        ${!running && result?.status === "review" ? html`<button class="primary" data-task="accept">Accept result</button>` : ""}
        ${!running && result?.status === "accepted" && source ? html`<button class="primary" data-task="share">Share in original thread</button>` : ""}
        ${saved ? html`<button data-task="review">Review preview</button><button data-task="discard">Discard preview</button>` : ""}
        ${draft ? html`<button data-task="draft">Open draft</button><button data-task="discard">Discard draft</button>` : ""}
        ${!saved && !draft && !running && !other && canRequest && ready ? html`<button data-task="select">${result ? "Request revision" : "Prepare request"}</button>` : ""}
        ${!running && !other && canRequest ? html`<button data-task="check">${check}</button>` : ""}
      </div>
    `}
    ${source && latest?.replyID ? html`<a class="back" href="#thread/${source.parentID || source.id}">View in thread ${icon("arrow")}</a>` : ""}
  </section>`;
}

function actions(label, keep = false) {
  return html`<div class="form-error" role="alert" hidden></div>
    <div class="modal-actions"><button type="button" data-action="cancel">Cancel</button>
      ${keep ? html`<button type="button" data-keep>Keep preview</button>` : ""}
      <button type="submit" class="primary">${label}</button></div>`;
}

function choose(item, agent, thread, previous, readOnly) {
  return html`<form class="check-form">
    <h2 id="dialog-title" tabindex="-1">${previous ? "Revise with Codex" : "Prepare a text request"}</h2>
    <p>${item.id} · ${agent.name}</p>
    ${previous ? html`<div class="check-text">${previous.text}</div>
      <label>Feedback<textarea name="feedback" required maxlength="4000" rows="3"></textarea></label>` : ""}
    ${thread.length ? html`<fieldset><legend>Optional messages · Choose up to five</legend>
      ${thread.map(m => html`<label class="check-option">
        <input type="checkbox" name="message" value="${m.id}"><span>${m.body}</span></label>`)}
    </fieldset>` : ""}
    <small>Only selected messages are included alongside the ticket, agent profile and any revision. Check for sensitive information.</small>
    ${readOnly ? html`<div class="form-error" role="alert" hidden></div><p>Copy any feedback you want to keep. A fresh preview needs an available request and an idle profile.</p>
      <div class="modal-actions"><button type="button" data-action="cancel">Close</button></div>` : actions("Preview request")}
  </form>`;
}

function disclosure(preview, input) {
  const field = (label, text) => html`<section><strong>${label}</strong><div class="check-text">${text}</div></section>`;
  return html`<form class="check-form">
    <h2 id="dialog-title" tabindex="-1">Review one Codex request</h2>
    <p>OpenAI will receive the instructions and text below. No files or tools are included.</p>
    <div>Codex CLI ${preview.version} · ${preview.model}<br>
      ChatGPT ${preview.plan} · Account fingerprint ${preview.account}</div>
    ${remaining(preview) ? html`<p>Session requests · ${remaining(preview)}. ${countHelp}</p>` : ""}
    ${field("Task instructions", preview.instructions)}
    ${field(input.TicketID + " · Title", input.Title)}
    ${input.Description ? field("Description", input.Description) : ""}
    ${field(input.AgentID + " · Agent", input.AgentName)}
    ${field("Role", input.AgentRole)}
    ${input.Instructions ? field("Agent instructions", input.Instructions) : ""}
    ${input.Messages.length ? input.Messages.map(m => field("Message " + m.ID, m.Body)) : html`<small>No thread messages selected.</small>`}
    ${input.PreviousResult ? html`${field("Previous result", input.PreviousResult)}${field("Feedback", input.Feedback)}` : ""}
    <details><summary>Exact task JSON</summary><div class="check-text">${preview.prompt}</div></details>
    <p class="cost">This run may use your ChatGPT allowance or credits. Charges may apply. Stopping cannot undo usage or charges. There is no API key fallback.</p>
    <small>The result is saved locally. Posting it to the thread requires a separate choice. Approval expires at ${new Date(preview.expiresAt).toLocaleTimeString()}.</small>
    <small>Keep a preview in this window to review another ticket. Checking or disconnecting the profile clears previews. Only one request runs at a time. Nothing is queued or retried automatically.</small>
    ${actions("Approve and run Codex", true)}
  </form>`;
}

export function setupTasks({ view, modal, context, request, exchange, error, render, blocked }) {
  let timer;
  modal.addEventListener("close", () => {
    if (!modal.open && modal.querySelector("[data-keep], [data-draft]")) modal.replaceChildren();
  });
  function observe(final = false) {
    clearTimeout(timer);
    const id = view.querySelector(".task")?.dataset.item;
    const active = context.state?.taskResults?.some(r => r.itemID === id && r.status === "running");
    if (!id || (!final && !monitor.pending.has(id) && !active)) return;
    timer = setTimeout(() => {
      if (blocked() || document.querySelector("dialog[open]")) observe(final);
      else context.refresh();
    }, final ? 100 : 950);
  }

  async function run(item, path, approval) {
    monitor.pending.add(item.id);
    render();
    document.querySelector("#task-title")?.focus();
    try {
      // Keep normal workspace requests available while this call waits for
      // the CLI. Re-read state afterwards rather than applying an old snapshot.
      await exchange(path, { action: "approve", approval, approved: true });
      observe(true);
    } catch (err) {
      monitor.pending.delete(item.id);
      if (!document.querySelector("dialog[open]")) render();
      error(item.id + " · Cannot confirm this run. Refresh before trying again. " + err.message);
    } finally {
      monitor.pending.delete(item.id);
    }
  }

  function openPreview(item, path, agent, previous, thread, draft) {
    const readOnly = !hasRequests(context.state.codex) || monitor.active(context.state).size > 0;
    modal.innerHTML = choose(item, agent, thread, previous, readOnly);
    const form = modal.querySelector("form");
    if (draft) {
      form.dataset.draft = "";
      for (const box of form.querySelectorAll("input[name=message]")) {
        box.checked = draft.messageIDs.includes(box.value);
        box.disabled = readOnly;
      }
      const feedback = form.querySelector("textarea");
      if (feedback) {
        feedback.value = draft.feedback;
        feedback.readOnly = readOnly;
      }
    }
    modal.showModal();
    if (readOnly) {
      form.onsubmit = event => event.preventDefault();
      return;
    }
    form.onsubmit = async event => {
      event.preventDefault();
      const submit = form.querySelector('[type="submit"]');
      if (submit.disabled) return;
      submit.disabled = true;
      try {
        const data = new FormData(form);
        const messages = thread.filter(m => data.getAll("message").includes(m.id));
        if (messages.length > 5) throw new Error("Select at most five messages.");
        const feedback = data.get("feedback") || "";
        const preview = await request(path, {
          action: "preview", messageIDs: messages.map(m => m.id), previousID: previous?.id || "", feedback,
        });
        if (!modal.open || !form.isConnected) return;
        const input = validatePreview(preview, { item, agent, previous, messages, feedback });
        review(item, path, preview, input);
      } catch (err) { error(err.message); }
      finally { submit.disabled = false; }
    };
  }

  function review(item, path, preview, input) {
    if (!matchesCount(context.state.codex, preview)) {
      error("The session request count changed. Refresh and preview again.");
      return;
    }
    modal.innerHTML = disclosure(preview, input);
    if (!modal.open) modal.showModal();
    modal.querySelector("h2").focus();
    modal.scrollTop = 0;
    const consent = modal.querySelector("form");
    const approve = consent.querySelector('[type="submit"]');
    if (monitor.active(context.state).size) {
      approve.disabled = true;
      error("This profile is busy. Keep this preview and return after the active request stops.");
    }
    function current() {
      if (!modal.open || !consent.isConnected) return false;
      if (!matchesCount(context.state.codex, preview)) {
        error("The session request count changed. Cancel and preview again.");
        return false;
      }
      if (!(Date.parse(preview.expiresAt) > Date.now())) {
        error("This request expired. Cancel and preview again.");
        return false;
      }
      return true;
    }
    consent.querySelector("[data-keep]").onclick = () => {
      if (!current()) return;
      const selection = { messageIDs: input.Messages.map(m => m.ID), feedback: input.Feedback };
      monitor.keep(context.state, item, preview, selection, () => {
        if (blocked() || document.querySelector("dialog[open]")) return;
        if (view.querySelector(".task")?.dataset.item === item.id) {
          const focused = document.activeElement.matches("[data-task]");
          render();
          if (focused) document.querySelector("#task-title")?.focus();
          error("Your preview expired. Prepare a new request.");
        }
      });
      modal.close();
      modal.replaceChildren();
      render();
      view.querySelector('[data-task="review"]')?.focus();
    };
    consent.onsubmit = event => {
      event.preventDefault();
      if (!current() || approve.disabled || monitor.active(context.state).size) return;
      monitor.discard(item.id);
      modal.close();
      modal.replaceChildren();
      run(item, path, preview.approval);
    };
  }

  view.addEventListener("click", async event => {
    const button = event.target.closest("[data-task]");
    if (!button || blocked()) return;
    const state = context.state;
    const id = button.closest(".task").dataset.item;
    const item = state.items.find(t => t.id === id);
    const { agent, result, latest } = task(state, item);
    const path = "/api/workspace/items/" + encodeURIComponent(id) + "/codex";
    const action = button.dataset.task;
    if (action === "discard") {
      monitor.discard(id);
      render();
      document.querySelector("#task-title")?.focus();
      return;
    }
    if (action === "review") {
      const preview = monitor.get(state, item);
      if (!preview) {
        render();
        error("The preview expired or changed. Prepare a new request.");
        return;
      }
      review(item, path, preview, JSON.parse(preview.prompt));
      return;
    }
    if (action === "select" || action === "draft") {
      const draft = monitor.draft(state, item);
      if (action === "draft" && !draft) return render();
      const source = state.messages.find(m => m.id === item.messageID);
      const root = source?.parentID || source?.id;
      const thread = root ? state.messages.filter(m => (m.parentID || m.id) === root) : [];
      openPreview(item, path, agent, result, thread, draft);
      return;
    }
    button.disabled = true;
    try {
      if (action === "check") {
        monitor.clear();
        await context.post("/api/codex/check", {});
      } else if (action === "cancel") {
        if (latest?.status !== "running" || latest.id !== button.dataset.result) throw new Error("The run changed. Refresh the ticket.");
        await context.post(path, { action, resultID: button.dataset.result });
      } else if (action === "accept" || action === "share") {
        const textDigest = await digest(result.text);
        await context.post(path, { action, approved: true, resultID: result.id, textDigest });
      }
      document.querySelector("#task-title")?.focus();
    } catch (err) { error(err.message); }
    finally { button.disabled = false; }
  });
  return observe;
}
