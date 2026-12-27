import { html, icon } from "./ui.js";

export function firstProject() {
  return html`<div class="welcome first-project">
    <div class="project-intro">
      <img src="/workspace/flow.svg" width="380" height="320" alt="">
      <div>
        <p class="project-kicker">Welcome to Workngn</p>
        <h2>Create your first project</h2>
        <p id="project-guide">You’ll start in <strong>#general</strong>, your first channel. Turn any message into a ticket on your project board.</p>
        <form id="first-project" data-kind="project">
          <label for="project-name">Project name</label>
          <input id="project-name" name="name" required maxlength="80" autocomplete="off"
            pattern=".*\\S.*" placeholder="e.g. Book club" aria-describedby="project-guide project-storage"
            aria-errormessage="project-name-error">
          <p id="project-name-error" role="alert" hidden></p>
          <button type="submit" class="primary">Create project ${icon("arrow")}</button>
        </form>
        <div id="project-storage">
          <svg class="glyph" aria-hidden="true" viewBox="0 0 24 24"><path d="M4 17V6a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v11M2 17h20l-1 3H3z"/></svg>
          <p><strong>Works offline without an account.</strong>
            Local data is unencrypted. Use a trusted device.</p>
        </div>
      </div>
    </div>
  </div>`;
}

export function setupFirstProject(input) {
  const error = input.form.querySelector("#project-name-error");
  input.addEventListener("invalid", event => {
    event.preventDefault();
    input.setAttribute("aria-invalid", "true");
    error.textContent = input.value ? "A project name can’t be just spaces." : "Enter a project name.";
    error.hidden = false;
    input.focus();
  });
  input.addEventListener("input", () => {
    if (!input.validity.valid) return;
    input.removeAttribute("aria-invalid");
    error.hidden = true;
  });
}

export function firstMessage(channel) {
  return html`<div class="project-empty first-message">
    <span class="tile">${icon("thread")}</span>
    <h2>Start a conversation</h2>
    <p>Write a note or a task in <strong>#${channel.name}</strong>. After you send it, choose <strong>Create ticket</strong> below the message to track it on your board.</p>
  </div>`;
}

export function firstTicket(channel) {
  return html`<div class="empty project-empty first-ticket">
    <span class="tile">${icon("ticket")}</span>
    <h2>No tickets yet</h2>
    <p>Choose <strong>New ticket</strong> to add a task here.${channel ?
      html` To link a conversation, choose <strong>Create ticket</strong> below a message.` : ""}</p>
    ${channel ? html`<a href="#channel/${channel.id}">Open #${channel.name} ${icon("arrow")}</a>` : ""}
  </div>`;
}
