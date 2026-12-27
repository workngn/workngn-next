import { canRequest as hasRequests, remaining, matchesCount, sessionNote, countHelp } from "./request-limit.js";
import { monitor, taskActivity } from "./task-monitor.js";
import { desktopHandlers } from "./desktop.js";
import { digest, validatePreview } from "./task-request.js";
import { html, icon } from "./ui.js";
import { labels, task, taskHistory, taskThread } from "./task-history.js";
export { stoppedSelection } from "./task-monitor.js";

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

function resultText(result, number) {
  return html`<h4>Run ${number} · ${result.agentName} · ${labels[result.status]}</h4>
    <div class="check-text" dir="auto">${result.text}</div>`;
}

export function taskPanel(state, item, source, fromGoal) {
  if (state.reviewAvailable) return "";
  const {
    agent, entries, latest, result, current, running, saved, draft, canRequest, ready, prepare, recover,
  } = task(state, item);
  if (!agent && !latest) return "";
  const owner = state.codex?.unlocked;
  const active = latest?.status === "running";
  const number = entries.indexOf(result) + 1;
  const status = running ? labels.running : current ? labels[current.status] : "Assigned to " + agent.name;
  const other = [...monitor.active(state)].find(id => id !== item.id);
  const recovery = recover(latest);
  const check = monitor.drafts.size ? "Check and clear drafts and previews" :
    monitor.held.size ? "Check and clear previews" : "Check connection";
  return html`<section class="checklist task" aria-labelledby="task-title" data-item="${item.id}">
    <header><span class="check-icon">${icon("agent")}</span>
      <div><h3 id="task-title" tabindex="-1">Codex · Text task</h3>
        <small>${status}</small>
      </div>
      ${owner && entries.length ? html`<button data-task="history" aria-haspopup="dialog">Run history (${entries.length})</button>` : ""}
    </header>
    ${fromGoal ? html`<a class="back" href="#project/${item.projectID}/goals/${item.id}">Back to goal · ${item.id}</a>` : ""}
    ${owner && sessionNote(state.codex) ? html`<p>${sessionNote(state.codex)}</p>` : ""}
    ${!owner || (!draft && canRequest && !running && !other && hasRequests(state.codex)) ? html`<p>${account(state.codex)}</p>` : ""}
    ${!owner ? "" : html`
      ${running ? html`<p role="status">Waiting for Codex. Stopping cannot undo usage or charges.</p>` : ""}
      ${other ? html`<p>This profile is busy on <a class="back" href="#item/${encodeURIComponent(other)}">${other}</a>. Nothing is queued.</p>` : ""}
      ${saved ? html`<p>Preview kept in this window until ${new Date(saved.expiresAt).toLocaleTimeString()}. This preview has not been approved.</p>` : ""}
      ${draft ? html`<p><strong>Needs new preview.</strong> Your choices are saved in this window only. Nothing is queued.</p>` : ""}
      ${!running && current?.status === "failed" ? html`<div class="run-note">Run ${entries.length} · ${current.log}
        ${result ? "You can still accept run " + number + "." : ""}</div>` : ""}
      ${!running && current?.status !== "failed" && current?.log ? html`<small>${current.log}</small>` : ""}
      ${result ? resultText(result, number) : ""}
      ${!running && result?.status === "review" ? html`<small>Accepting saves this result locally. Sharing is a separate step.</small>` : ""}
      ${result?.status === "accepted" && source ? html`<small>Sharing posts the full result as a reply from you. Anyone with local workspace access can read it.</small>` : ""}
      ${!result && !draft && canRequest && !running && ready ? html`<small>Preview the ticket, agent instructions and optional messages before sending anything to OpenAI.</small>` : ""}
      <div class="check-actions">
        ${active ? html`<button data-task="cancel" data-result="${latest.id}">Stop run</button>` : ""}
        ${!running && result?.status === "review" ? html`<button class="primary" data-task="accept">Accept result</button>` : ""}
        ${!running && result?.status === "accepted" && source ? html`<button class="primary" data-task="share">Share in original thread</button>` : ""}
        ${saved ? html`<button data-task="review">Review preview</button><button data-task="discard">Discard preview</button>` : ""}
        ${draft ? html`<button data-task="draft">Open draft</button><button data-task="discard">Discard draft</button>` : ""}
        ${recovery ? html`<button data-task="recover">Recover stopped request</button>` : ""}
        ${prepare && other ? html`<button data-task="compose">Prepare local draft</button>` : ""}
        ${prepare && !other ? html`<button data-task="select">${result ? "Request revision" : "Prepare request"}</button>` : ""}
        ${!running && !other && canRequest ? html`<button data-task="check">${check}</button>` : ""}
      </div>
    `}
    ${source && result?.replyID ? html`<a class="back" href="#thread/${source.parentID || source.id}/${result.replyID}/review">View in thread ${icon("arrow")}</a>` : ""}
  </section>`;
}

function choose(item, agent, thread, previous, readOnly, busy, recovering) {
  return html`<form class="check-form">
    <h2 id="dialog-title" tabindex="-1">${previous ? "Revise with Codex" : "Prepare a text request"}</h2>
    <p>${item.id} · ${agent.name}</p>
    ${recovering ? html`<p>Check the choices from run ${recovering} against the current ticket and agent. The stopped request may have used credits. Nothing will run without a new preview and approval.</p>` : ""}
    ${previous ? html`<div class="check-text">${previous.text}</div>
      <label>Feedback<textarea name="feedback" required maxlength="4000" rows="3"></textarea></label>` : ""}
    ${thread.length ? html`<fieldset><legend>Optional messages · Choose up to five</legend>
      ${thread.map(m => html`<label class="check-option">
        <input type="checkbox" name="message" value="${m.id}"><span>${m.body}</span></label>`)}
    </fieldset>` : ""}
    <small>Only selected messages are included alongside the ticket, agent profile and any revision. Check for sensitive information.</small>
    <div class="form-error" role="alert" hidden></div>
    ${readOnly ? html`<p>Copy any feedback you want to keep. A fresh preview needs an available request.</p>` :
      html`<p>${busy ? "This profile is busy. " : ""}Keep a draft in this window without contacting Codex. Return for a fresh preview before approval.</p>`}
    <div class="modal-actions">
      <button type="button" data-action="cancel">${readOnly ? "Close" : "Cancel"}</button>
      ${readOnly ? "" : html`<button type="button" data-save-draft>Keep draft</button>`}
      ${readOnly || busy ? "" : html`<button type="submit" class="primary">Preview request</button>`}
    </div>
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
    <div class="form-error" role="alert" hidden></div>
    <div class="modal-actions"><button type="button" data-action="cancel">Cancel</button>
      <button type="button" data-keep>Keep preview</button>
      <button type="submit" class="primary">Approve and run Codex</button></div>
  </form>`;
}

export function setupTasks({ view, agents, navigate, modal, context, request, exchange, error, render, blocked }) {
  let timer;
  function activityLink(id) {
    return agents.querySelector('[data-activity-ticket="' + id + '"]');
  }
  // A pending marker or an expired preview can change without a workspace
  // revision. Leave the directory, selection and any edits in place.
  function updateActivity() {
    const panel = agents.querySelector(".task-activity");
    if (agents.hidden || !panel) return;
    const open = panel.querySelector("details")?.open;
    const focused = document.activeElement.closest(".run-row")?.dataset.item;
    panel.outerHTML = taskActivity(context.state);
    const more = agents.querySelector(".task-activity details");
    if (more && open) more.open = true;
    if (focused) activityLink(focused)?.focus({ preventScroll: true });
  }

  function goalRow(id) {
    return view.querySelector('[data-subtask="' + id + '"]');
  }
  function focus(id, action) {
    const row = goalRow(id);
    const control = action && (row || view).querySelector('[data-task="' + action + '"]');
    (control || row?.querySelector("[data-goal-task]") || row?.querySelector("a") || document.querySelector("#task-title"))?.focus();
  }
  modal.addEventListener("close", () => {
    if (!modal.open && modal.querySelector("[data-keep], [data-draft], .task-history")) modal.replaceChildren();
  });
  function observe(final = false) {
    clearTimeout(timer);
    const id = view.querySelector(".task")?.dataset.item;
    const active = context.state?.taskResults?.some(r => r.itemID === id && r.status === "running");
    if (view.querySelector(".goals")) {
      // Workspace revision checks preserve focus across unrelated rows.
      // Only force a final fetch to clear this window’s pending marker.
      if (!final) return;
    } else if (!id || (!final && !monitor.pending.has(id) && !active)) return;
    timer = setTimeout(() => {
      if (blocked() || document.querySelector("dialog[open]")) observe(final);
      else context.refresh();
    }, final ? 100 : 950);
  }

  async function run(item, path, approval) {
    monitor.pending.add(item.id);
    render();
    focus(item.id);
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
      updateActivity();
    }
  }

  function openPreview(item, path, agent, previous, thread, draft, recovering, goalRevision) {
    const readOnly = !hasRequests(context.state.codex);
    const busy = monitor.active(context.state).size > 0;
    const original = monitor.context(context.state, item);
    modal.innerHTML = choose(item, agent, thread, previous, readOnly, busy, recovering);
    const form = modal.querySelector("form");
    form.dataset.draft = "";
    if (draft) {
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
    if (!modal.open) modal.showModal();
    else {
      form.querySelector("h2").focus();
      modal.scrollTop = 0;
    }
    if (readOnly) {
      form.onsubmit = event => event.preventDefault();
      return;
    }
    function choices() {
      const data = new FormData(form);
      const selected = new Set(data.getAll("message"));
      const messages = thread.filter(m => selected.has(m.id));
      if (messages.length > 5) throw new Error("Select at most five messages.");
      return { messages, feedback: data.get("feedback") || "" };
    }
    const keep = form.querySelector("[data-save-draft]");
    keep.onclick = () => {
      try {
        const { messages, feedback } = choices();
        const current = context.state.items.find(row => row.id === item.id);
        if (!current || monitor.context(context.state, current) !== original ||
            !monitor.saveDraft(context.state, current, { messageIDs: messages.map(m => m.id), feedback })) {
          throw new Error("The ticket or connection changed. Check it before preparing a draft.");
        }
        modal.close();
        modal.replaceChildren();
        render();
        focus(item.id, "draft");
      } catch (err) { error(err.message); }
    };
    form.onsubmit = async event => {
      event.preventDefault();
      const submit = form.querySelector('[type="submit"]');
      if (!submit || submit.disabled || monitor.active(context.state).size) return;
      submit.disabled = keep.disabled = true;
      try {
        const { messages, feedback } = choices();
        const preview = await request(path, {
          action: "preview", goalRevision, messageIDs: messages.map(m => m.id), previousID: previous?.id || "", feedback,
        });
        if (!modal.open || !form.isConnected) return;
        const input = validatePreview(preview, { item, agent, previous, messages, feedback });
        review(item, path, { ...preview, goalRevision }, input);
      } catch (err) { error(err.message); }
      finally { submit.disabled = keep.disabled = false; }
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
        updateActivity();
        if (blocked() || document.querySelector("dialog[open]")) return;
        if (view.querySelector(".task")?.dataset.item === item.id || goalRow(item.id)) {
          const focused = document.activeElement.closest("[data-item]")?.dataset.item === item.id;
          render();
          if (focused) focus(item.id, "draft");
          error("Your preview expired. Open the draft to preview again.");
        }
      });
      modal.close();
      modal.replaceChildren();
      render();
      focus(item.id, "review");
    };
    consent.onsubmit = event => {
      event.preventDefault();
      if (!current() || approve.disabled || monitor.active(context.state).size) return;
      // Keep choices if another window started first. An actual run changes
      // the result ID and immediately invalidates this local fallback.
      monitor.saveDraft(context.state, item, {
        messageIDs: input.Messages.map(m => m.ID), feedback: input.Feedback,
      });
      modal.close();
      modal.replaceChildren();
      run(item, path, preview.approval);
    };
  }

  async function handleTask(event) {
    const directory = event.currentTarget === agents;
    const button = event.target.closest(directory ? "[data-supervise]" : "[data-task]");
    if (!button || blocked() || event.currentTarget.hidden || modal.open) return;
    const state = context.state;
    if (state.reviewAvailable || !state.codex?.unlocked) return;
    const goal = button.closest("[data-goal-task]");
    const id = (goal || button.closest(directory ? ".run-row" : ".task")).dataset.item;
    const item = state.items.find(t => t.id === id);
    if (!item) return;
    const { agent, result, latest, entries, recover } = task(state, item);
    const path = "/api/workspace/items/" + encodeURIComponent(id) + "/codex";
    const action = directory ? button.dataset.supervise : button.dataset.task;
    if (directory && (!["cancel", "recover"].includes(action) || !latest?.id || latest.id !== button.dataset.result)) {
      return error("The run changed. Refresh the ticket.");
    }
    if (action === "history") {
      if (state.reviewAvailable || !state.codex?.unlocked || !entries.length) return;
      function show(before) {
        modal.innerHTML = taskHistory(state, item, before);
        if (!modal.open) modal.showModal();
        modal.querySelector("h2").focus();
        modal.scrollTop = 0;
        modal.querySelector(".task-history").onclick = event => {
          const control = event.target.closest("[data-before], [data-restore]");
          if (!control || blocked()) return;
          if (state !== context.state) return error("The ticket changed. Close this window and check the ticket again.");
          if (control.dataset.before) return show(Number(control.dataset.before));
          const number = Number(control.dataset.restore);
          const selection = task(state, item).recover(entries[number - 1]);
          if (!selection) return error("Check the current ticket and agent before preparing another request.");
          openPreview(item, path, agent, result, taskThread(state, item), selection, number);
        };
      }
      show();
      return;
    }
    if (action === "discard") {
      const preview = monitor.get(state, item);
      monitor.discard(id);
      if (preview) {
        try { await context.post(path, { action: "discard", approval: preview.approval }); }
        catch (err) {
          render();
          error("Cleared in this window. Could not confirm removal on the server. " + err.message);
        }
      } else render();
      focus(id);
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
    if (["select", "draft", "compose", "recover"].includes(action)) {
      const draft = action === "recover" ? recover(latest) : monitor.draft(state, item);
      if ((action === "draft" || action === "recover") && !draft) return render();
      const thread = taskThread(state, item);
      const plan = goal && state.plans.find(p => p.tasks.some(task => task.itemID === id));
      const revision = plan ? state.planRevisions[plan.parentID] : undefined;
      if (goal && !revision) return;
      if (directory) navigate("#item/" + encodeURIComponent(id) + "/task");
      openPreview(item, path, agent, result, thread, draft, action === "recover" && entries.length, revision);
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
      if (directory) {
        if (!agents.hidden && document.activeElement === document.body) activityLink(id)?.focus();
      } else focus(id);
    } catch (err) { error(err.message); }
    finally { button.disabled = false; }
  }
  view.addEventListener("click", handleTask);
  agents.addEventListener("click", handleTask);
  return observe;
}
