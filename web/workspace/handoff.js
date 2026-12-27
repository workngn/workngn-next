import { html, icon } from "./ui.js";
import { digest } from "./task-request.js";

const attribution = "User supplied, unverified";
const labels = { review: "Ready for review", accepted: "Accepted locally", shared: "Shared in thread" };

function versions(state, id) {
  return (state.handoffs || []).filter(entry => entry.itemID === id);
}

function answer(entry) {
  return html`<div class="check-text" dir="auto">${entry.text}</div>
    <details><summary>Saved prompt</summary><div class="check-text">${entry.prompt}</div></details>`;
}

export function handoffPanel(state, item, source) {
  const entries = versions(state, item.id);
  const last = entries.at(-1);
  if (state.reviewAvailable || (!last && item.status === "done")) return "";
  const agent = state.agents.find(a => a.id === item.assigneeID);
  const changed = last?.item && (Object.keys(last.item).some(k => last.item[k] !== item[k]) ||
    Object.keys(last.agent).some(k => last.agent[k] !== (agent?.[k] ?? "")));
  const editable = item.status !== "done" && (!last || last.status === "review");
  return html`<section class="checklist handoff" data-item="${item.id}" aria-labelledby="handoff-title">
    <header><span class="check-icon">${icon("arrow")}</span>
      <div><h3 id="handoff-title" tabindex="-1">Manual handoff</h3>
        <small>${last ? "Version " + entries.length + " · " + labels[last.status] : "Use a tool of your choice"}</small>
      </div>
    </header>
    ${last ? html`<div><strong>External answer</strong><small>${attribution}</small>${answer(last)}</div>
      ${entries.length > 1 ? html`<details><summary>Earlier answers (${entries.length - 1})</summary>
        ${entries.slice(0, -1).map((entry, i) => html`<h4>Version ${i + 1} · ${attribution}</h4>${answer(entry)}`)}
      </details>` : ""}
      <small>Anyone with access to this local workspace can read saved prompts and answers.</small>`
      : html`<p>Copy a prompt and paste the answer here for review. Workngn won’t open a tool or send a request.</p>`}
    <div class="check-actions">
      ${last?.status === "review" && editable && !changed ? html`<button class="primary" data-handoff="accept">Accept answer</button>` : ""}
      ${editable ? html`<button data-handoff="prepare">${last ? "Prepare revision" : "Prepare handoff"}</button>` : ""}
      ${last?.status === "accepted" && source ? html`<button data-handoff="share">Share answer in thread</button>` : ""}
      ${last?.status === "shared" && source ? html`<a class="back" href="#thread/${source.parentID || source.id}">View in thread ${icon("arrow")}</a>` : ""}
    </div>
    ${last?.status === "review" ? html`<small>${!editable
      ? "Reopen this ticket before accepting or revising the answer."
      : changed ? "The ticket or agent changed. Prepare a revision with the current details."
        : "Accepting ends revisions. Sharing is a separate step."}</small>` : ""}
  </section>`;
}

// Check the entire serialized prompt so additional or duplicate fields cannot
// ride along with the selected messages.
export function verifyHandoff(preview, item, agent, messages, previous, feedback) {
  const fields = {
    ticketID: item.id, title: item.title, description: item.description,
    agentName: agent?.name || "", agentRole: agent?.role || "", instructions: agent?.instructions || "",
    messages: messages.map(({ id, body }) => ({ id, body })),
    feedback, previousResult: previous?.text || "",
  };
  const wire = JSON.stringify(fields, null, 2);
  const escaped = wire.replace(/[\u2028\u2029]/g, c => "\\u" + c.charCodeAt(0).toString(16).padStart(4, "0"));
  if (preview.prompt !== escaped || !/^[a-f0-9]{64}$/.test(preview.digest)) {
    throw new Error("The ticket or selected context changed. Close this dialog and preview the handoff again.");
  }
}

function form(title, body, submit) {
  return html`<form class="check-form handoff-form">
    <h2 id="dialog-title" tabindex="-1">${title}</h2>
    ${body}
    <div class="form-error" role="alert" hidden></div>
    <div class="modal-actions">
      <button type="button" data-action="cancel">Cancel</button>
      <button type="submit" class="primary">${submit}</button>
    </div>
  </form>`;
}

function selectContext(messages, previous) {
  return form(previous ? "Prepare revision" : "Prepare handoff", html`
    <p>Include the ticket title, description and any assigned agent’s name, role and instructions.</p>
    ${previous ? html`<label>Feedback for the previous answer
      <textarea name="feedback" required rows="3" maxlength="4000" spellcheck="false"></textarea></label>
      <small>The prompt includes the previous answer and this feedback.</small>` : ""}
    ${messages.length ? html`<fieldset><legend>Include up to five messages (optional)</legend>
      ${messages.map(m => html`<label class="check-option">
        <input type="checkbox" name="message" value="${m.id}">
        <span dir="auto">${m.body}</span></label>`)}
    </fieldset>` : ""}`, "Preview prompt");
}

function pasteAnswer() {
  return form("Review the prompt", html`
    <p>Check for sensitive information. Copy only if you want to use a separate tool. Its privacy rules and charges may apply.</p>
    <label>Exact prompt<textarea readonly name="prompt" rows="8" spellcheck="false"></textarea></label>
    <div class="check-actions"><button type="button" data-copy>Copy prompt</button><small role="status"></small></div>
    <label>Paste the external answer
      <textarea name="answer" rows="5" required spellcheck="false" autocomplete="off"></textarea></label>
    <small>Up to 15,000 characters. Saving retains the prompt and answer unencrypted for everyone with access to this workspace. Nothing is posted to the thread.</small>`, "Save for review");
}

function enableCopy(form, prompt) {
  const field = form.elements.prompt;
  field.value = prompt;
  const status = form.querySelector('[role="status"]');
  form.querySelector("[data-copy]").onclick = async event => {
    if (!event.isTrusted) return;
    try {
      await navigator.clipboard.writeText(prompt);
      status.textContent = "Prompt copied.";
    } catch {
      field.focus();
      field.select();
      status.textContent = "Use your device’s Copy command on the selected prompt.";
    }
  };
}

export function setupHandoff({ view, modal, context, request, error, blocked }) {
  view.addEventListener("click", event => {
    const button = event.target.closest("[data-handoff]");
    if (!button || blocked() || modal.open) return;
    const { state } = context;
    const id = button.closest(".handoff").dataset.item;
    const item = state.items.find(t => t.id === id);
    const agent = state.agents.find(a => a.id === item.assigneeID);
    const previous = versions(state, id).at(-1);
    const source = state.messages.find(m => m.id === item.messageID);
    const messages = source ? state.messages.filter(m => (m.parentID || m.id) === (source.parentID || source.id)) : [];
    const path = "/api/workspace/items/" + encodeURIComponent(id) + "/handoff";
    const action = button.dataset.handoff;
    const route = location.hash;

    function show(markup, submit) {
      modal.innerHTML = markup;
      if (!modal.open) modal.showModal();
      modal.scrollTop = 0;
      modal.querySelector("h2").focus();
      const form = modal.querySelector("form");
      form.onsubmit = async event => {
        event.preventDefault();
        const save = form.querySelector('[type="submit"]');
        if (save.disabled || blocked()) return;
        save.disabled = true;
        const cancel = form.querySelector('[data-action="cancel"]');
        cancel.disabled = true;
        error();
        try { await submit(form); }
        catch (err) { if (form.isConnected && modal.open) error(err.message); }
        finally { save.disabled = cancel.disabled = false; }
      };
      return form;
    }

    async function save(body) {
      await context.post(path, body);
      if (location.hash !== route) return;
      modal.close();
      view.querySelector("#handoff-title")?.focus();
    }

    if (action === "accept" || action === "share") {
      const share = action === "share";
      const text = share ? "External answer · " + id + " · " + attribution + "\n\n" + previous.text : previous.text;
      show(form(share ? "Share in the original thread?" : "Accept this answer?", html`
        <p>${share ? "This posts the following text as your reply." : "Accepting ends revisions and keeps the answer local."}</p>
        <strong>${attribution}</strong>
        <div class="check-text" dir="auto">${text}</div>`, share ? "Post reply" : "Accept locally"),
      async () => save({ action, resultID: previous.id, textDigest: await digest(previous.text) }));
      return;
    }

    show(selectContext(messages, previous), async form => {
      const data = new FormData(form);
      const selected = messages.filter(m => data.getAll("message").includes(m.id));
      const feedback = data.get("feedback") || "";
      if (selected.length > 5) throw new Error("Select up to five messages.");
      if (previous && !feedback.trim()) throw new Error("Enter feedback for the previous answer.");
      const selection = { messageIDs: selected.map(m => m.id), previousID: previous?.id || "", feedback };
      const preview = await request(path, { action: "preview", ...selection });
      if (!modal.open || !form.isConnected || location.hash !== route) return;
      verifyHandoff(preview, item, agent, selected, previous, feedback);
      const paste = show(pasteAnswer(), async form => {
        const text = form.elements.answer.value;
        if (!text.trim() || Array.from(text).length > 15000) throw new Error("Enter an answer of up to 15,000 characters.");
        await save({ action: "submit", ...selection, digest: preview.digest, text });
      });
      enableCopy(paste, preview.prompt);
    });
  });
}
