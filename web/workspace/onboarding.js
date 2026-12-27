import { plannerButton } from "./offline-planner.js";
import { html, icon } from "./ui.js";

export function firstProject() {
  return html`<div class="welcome first-project">
    <div class="project-intro">
      <img src="/workspace/flow.svg" width="380" height="320" alt="">
      <div>
        <p class="project-kicker">Welcome to Workngn</p>
        <h2>Create your first project</h2>
        <p id="project-guide">Start in <strong>#general</strong>, your first channel. Send a message or turn notes into a ticket.</p>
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

export function firstMessage(channel, ticket) {
  if (channel.name === "general" && !ticket) {
    return html`<div class="project-empty first-message">
      <span class="tile">${icon("ticket")}</span>
      <h2>Turn notes into a ticket</h2>
      <p class="planner-intro">Preview a plan on this device using sample notes or your own.</p>
      ${plannerButton(channel.projectID)}
      <small>Or send a message in <strong>#general</strong> and choose <strong>Create ticket</strong> below it.</small>
    </div>`;
  }
  return html`<div class="project-empty first-message">
    <span class="tile">${icon("thread")}</span>
    <h2>Start a conversation</h2>
    <p>Write in <strong>#${channel.name}</strong>, then choose <strong>Create ticket</strong> below your message to track it.</p>
    ${channel.name === "general" ? html`<a class="saved-plan" href="#item/${ticket.id}">${icon("ticket")}
      <span>${ticket.id} · ${ticket.title}</span> ${icon("arrow")}</a>` : ""}
  </div>`;
}

export function firstTicket(channel) {
  return html`<div class="empty project-empty first-ticket">
    <span class="tile">${icon("ticket")}</span>
    <h2>No tickets yet</h2>
    <p>Choose <strong>New ticket</strong> to add a task here.${channel ?
      html` To link a conversation, choose <strong>Create ticket</strong> below a message.` : ""}</p>
    ${channel ? plannerButton(channel.projectID) : ""}
    ${channel ? html`<a href="#channel/${channel.id}">Open #${channel.name} ${icon("arrow")}</a>` : ""}
  </div>`;
}
