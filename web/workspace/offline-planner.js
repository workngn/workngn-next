import { html, icon } from "./ui.js";

const example = "Invite the group\n! Choose a meeting place\nWhich day works best?\nSend a reminder";

export function planNotes(notes) {
  const tasks = new Set(), urgent = new Set(), questions = new Set();
  for (const raw of notes.split("\n")) {
    const line = raw.trimStart().replace(/^[-*•]\s+/, "").trim();
    if (!line) continue;
    if (/[?؟？]$/.test(line)) questions.add(line);
    else if (/^!\s+/.test(line)) urgent.add(line.slice(1).trim());
    else tasks.add(line);
  }
  const [first, ...rest] = new Set([...urgent, ...tasks]);
  return [
    ["Next step", first ? [first] : []], ["Then", rest], ["Open questions", [...questions]],
  ].filter(([, lines]) => lines.length);
}

export function plannerButton(projectID) {
  return html`<button type="button" class="planner-start" data-planner="${projectID}" aria-haspopup="dialog">
    ${icon("agent")} Try the offline planner ${icon("arrow")}</button>`;
}

export function setupPlanner({ view, modal, context, request, navigate, error }) {
  view.addEventListener("click", event => {
    const trigger = event.target.closest("[data-planner]");
    if (!trigger || modal.open || context.state.reviewAvailable) return;
    const project = context.state.projects.find(p => p.id === trigger.dataset.planner);
    if (!project) return;
    let title = "Plan a get-together", notes = example;
    const route = location.hash;
    function show(review = false) {
      const sections = planNotes(notes);
      modal.innerHTML = html`<form class="planner check-form">
        <div class="planner-step">${icon("agent")} Offline planner · Step ${review ? 2 : 1} of 2</div>
        <h2 id="dialog-title" tabindex="-1">${review ? title : "Turn notes into a plan"}</h2>
        ${review ? html`
          <div class="planner-result">${sections.map(([heading, lines]) => html`
            <section><h3>${heading}</h3><ul>${lines.map(line => html`<li dir="auto">${line}</li>`)}</ul></section>`)}</div>
          <small>Save this plan as one ticket assigned to you in <strong>${project.name}</strong>. Nothing will be posted to chat.</small>`
        : html`<p>Use the example or your own notes. This agent sorts them on your device using simple rules.</p>
          <label>Plan title<input name="title" required maxlength="200" value="${title}"></label>
          <label>Notes<textarea name="notes" required maxlength="4000" rows="5" aria-describedby="planner-help"></textarea></label>
          <small id="planner-help">One task per line. Start with <strong>!</strong> and a space to put a task first. Questions ending in <strong>?</strong> go in a separate list.</small>`}
        <div class="form-error" role="alert" hidden></div>
        <div class="modal-actions">
          <button type="button" data-action="cancel">Cancel</button>
          ${review ? html`<button type="button" data-back>Back</button>` : ""}
          <button class="primary" type="submit">${review ? "Save as ticket" : "Preview plan"}</button>
        </div>
      </form>`;
      const form = modal.querySelector("form");
      if (review) form.querySelector("[data-back]").onclick = () => show();
      else form.elements.notes.value = notes;
      if (!modal.open) modal.showModal();
      modal.scrollTop = 0;
      if (review) form.querySelector("h2").focus();
      else {
        form.elements.title.focus();
        form.elements.title.select();
      }
      form.onsubmit = async event => {
        event.preventDefault();
        const submit = form.querySelector("[type=submit]");
        if (submit.disabled || !modal.open || location.hash !== route) return;
        if (!review) {
          title = form.elements.title.value.trim();
          notes = form.elements.notes.value;
          if (!title || !planNotes(notes).length) {
            error("Enter a title and at least one task or question.");
            (title ? form.elements.notes : form.elements.title).focus();
            return;
          }
          show(true);
          return;
        }
        const description = sections.map(([heading, lines]) =>
          heading + "\n" + lines.map(line => "• " + line).join("\n")).join("\n\n");
        for (const button of form.elements) button.disabled = true;
        try {
          const id = await request("/api/workspace/items", {
            projectID: project.id, title, description, assigneeID: "me",
          });
          if (!modal.open || !form.isConnected || location.hash !== route) return;
          modal.close();
          navigate("#item/" + encodeURIComponent(id));
          document.querySelector("#notice").textContent = "Plan saved as ticket " + id;
        } catch (err) {
          if (form.isConnected && modal.open) error(err.message);
          for (const button of form.elements) button.disabled = false;
        }
      };
    }
    show();
    modal.addEventListener("close", () => {
      if (!modal.open && modal.querySelector(".planner")) modal.replaceChildren();
    }, { once: true });
  });
}
