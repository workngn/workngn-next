import { desktopHandlers } from "./desktop.js";
import { digest, validatePreview } from "./task-request.js";
import { html, icon } from "./ui.js";

const labels = {
  running: "Running", review: "Ready to review", failed: "Run stopped",
  accepted: "Accepted", shared: "Shared in thread",
};
let pending;

export function taskPending() { return Boolean(pending); }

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
  const ready = owner && state.codex.ready;
  const active = latest?.status === "running";
  const earlier = entries.filter(r => r.text && r !== result);
  const canRequest = agent && item.status !== "done" && !["accepted", "shared"].includes(result?.status);
  const running = active || pending === item.id;
  return html`<section class="checklist task" aria-labelledby="task-title" data-item="${item.id}">
    <header><span class="check-icon">${icon("agent")}</span>
      <div><h3 id="task-title" tabindex="-1">Codex · Text task</h3>
        <small>${latest ? labels[latest.status] : "Assigned to " + agent.name}</small>
      </div>
    </header>
    ${!owner || canRequest ? html`<p>${account(state.codex)}</p>` : ""}
    ${!owner ? "" : html`
      ${running ? html`<p role="status">Waiting for Codex. Stopping cannot undo usage or charges.</p>` : ""}
      ${latest?.log ? html`<small>${latest.log}</small>` : ""}
      ${result ? resultText(result) : ""}
      ${earlier.length ? html`<details><summary>Earlier drafts (${earlier.length})</summary>
        ${earlier.map(resultText)}</details>` : ""}
      ${!running && result?.status === "review" ? html`<small>Accepting saves this result locally. Sharing is a separate step.</small>` : ""}
      ${result?.status === "accepted" && source ? html`<small>Sharing posts the full result as a reply from you. Anyone with local workspace access can read it.</small>` : ""}
      ${!result && canRequest && !running ? html`<small>Preview the ticket, agent instructions and optional messages before sending anything to OpenAI.</small>` : ""}
      <div class="check-actions">
        ${active ? html`<button data-task="cancel">Stop run</button>` : ""}
        ${!running && result?.status === "review" ? html`<button class="primary" data-task="accept">Accept result</button>` : ""}
        ${!running && result?.status === "accepted" && source ? html`<button class="primary" data-task="share">Share in original thread</button>` : ""}
        ${!running && canRequest && ready ? html`<button data-task="select">${result ? "Request revision" : "Prepare request"}</button>` : ""}
        ${!running && canRequest ? html`<button data-task="check">Check connection</button>` : ""}
      </div>
    `}
    ${source && latest?.replyID ? html`<a class="back" href="#thread/${source.parentID || source.id}">View in thread ${icon("arrow")}</a>` : ""}
  </section>`;
}

function actions(label) {
  return html`<div class="form-error" role="alert" hidden></div>
    <div class="modal-actions"><button type="button" data-action="cancel">Cancel</button>
      <button type="submit" class="primary">${label}</button></div>`;
}

function choose(item, agent, thread, previous) {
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
    ${actions("Preview request")}
  </form>`;
}

function disclosure(preview, input) {
  const field = (label, text) => html`<section><strong>${label}</strong><div class="check-text">${text}</div></section>`;
  return html`<form class="check-form">
    <h2 id="dialog-title" tabindex="-1">Review one Codex request</h2>
    <p>OpenAI will receive the instructions and text below. No files or tools are included.</p>
    <div>Codex CLI ${preview.version} · ${preview.model}<br>
      ChatGPT ${preview.plan} · Account fingerprint ${preview.account}</div>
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
    ${actions("Approve and run Codex")}
  </form>`;
}

export function setupTasks({ view, modal, context, request, exchange, error, render, blocked }) {
  let timer;
  function observe(final = false) {
    clearTimeout(timer);
    const id = view.querySelector(".task")?.dataset.item;
    const active = context.state?.taskResults?.some(r => r.itemID === id && r.status === "running");
    if (!final && (!id || (pending !== id && !active))) return;
    timer = setTimeout(() => {
      if (blocked() || document.querySelector("dialog[open]")) observe(final);
      else context.refresh();
    }, final ? 100 : 950);
  }

  async function run(item, path, approval) {
    pending = item.id;
    render();
    document.querySelector("#task-title")?.focus();
    try {
      // Keep normal workspace requests available while this call waits for
      // the CLI. Re-read state afterwards rather than applying an old snapshot.
      await exchange(path, { action: "approve", approval, approved: true });
      observe(true);
    } catch (err) {
      pending = undefined;
      clearTimeout(timer);
      render();
      error("Cannot confirm this run. Refresh before trying again. " + err.message);
    } finally {
      pending = undefined;
    }
  }

  function openPreview(item, path, agent, previous, thread) {
    modal.innerHTML = choose(item, agent, thread, previous);
    modal.showModal();
    const form = modal.querySelector("form");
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
        modal.innerHTML = disclosure(preview, input);
        modal.querySelector("h2").focus();
        modal.scrollTop = 0;
        const consent = modal.querySelector("form");
        consent.onsubmit = event => {
          event.preventDefault();
          if (!modal.open || !consent.isConnected) return;
          if (!(Date.parse(preview.expiresAt) > Date.now())) {
            error("This request expired. Cancel and preview again.");
            return;
          }
          modal.close();
          modal.replaceChildren();
          run(item, path, preview.approval);
        };
      } catch (err) { error(err.message); }
      finally { submit.disabled = false; }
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
    if (action === "select") {
      const source = state.messages.find(m => m.id === item.messageID);
      const root = source?.parentID || source?.id;
      const thread = root ? state.messages.filter(m => (m.parentID || m.id) === root) : [];
      openPreview(item, path, agent, result, thread);
      return;
    }
    button.disabled = true;
    try {
      if (action === "check") await context.post("/api/codex/check", {});
      else if (action === "cancel") await context.post(path, { action, resultID: latest.id });
      else if (action === "accept" || action === "share") {
        const textDigest = await digest(result.text);
        await context.post(path, { action, approved: true, resultID: result.id, textDigest });
      }
      document.querySelector("#task-title")?.focus();
    } catch (err) { error(err.message); }
    finally { button.disabled = false; }
  });
  return observe;
}
