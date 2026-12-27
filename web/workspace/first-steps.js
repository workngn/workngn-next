import { html, icon } from "./ui.js";

// Keep the header clear once people have moved beyond their first few tickets.
const established = state => state.projects.length > 1 || state.items.length > 3;

export function firstSteps(state) {
  if (state.reviewAvailable) return null;
  const { projects, items, agents, channels, messages, checklists = [] } = state;
  const steps = [
    ["Create a project", projects.length > 0],
    ["Save a ticket", items.length > 0],
    ["Create a Local demo agent", agents.some(a => a.provider === "demo")],
    ["Accept a local checklist", checklists.some(c => c.acceptedAt)],
  ];
  const count = steps.filter(([, done]) => done).length;
  const current = steps.findIndex(([, done]) => !done);
  const quiet = current < 0 || established(state);
  const next = (hint, action, route, focus) => ({ steps, current, count, quiet, hint, action, route, focus });
  if (current < 0) return next("Your first checklist is accepted. Sharing it in a thread is a separate choice.", "Done");
  if (current === 0) return next("Give your project a name. It opens with a channel called #general.", "Name your project", "#start", "#project-name");
  if (current === 2) {
    const open = !agents.length && items.find(t => !t.assigneeID && t.status !== "done");
    const hint = "Give the profile a name and role. Choose Local demo for offline assignment. No model runs.";
    return open ? next(hint, "Create and assign", "#item/" + open.id, "[data-first-agent]") :
      next(hint, "Open Agents", "#agents", ".agent-toolbar button.primary");
  }
  if (current === 3) {
    const pending = checklists.at(-1);
    if (pending) return next("Read the checklist. Accept it privately or revise the selection.", "Review checklist",
      "#item/" + pending.input.item.id + "/check");
    const linked = items.find(t => t.messageID);
    if (linked) return next("Choose messages, preview the selection and approve creation. This offline tool formats lines without running an agent.",
      "Open local checklist", "#item/" + linked.id + "/check");
  }
  const used = new Set(items.map(t => t.messageID));
  const message = messages.find(m => !used.has(m.id));
  const intro = current === 3 ? "A local checklist needs a ticket linked to a message. " : "";
  if (message) return next(intro + "Choose Create ticket below the message and save it.", "Go to message",
    message.parentID ? "#thread/" + message.parentID : "#channel/" + message.channelID,
    "#message-" + message.id + " [data-action=ticket]");
  return next(intro + "Send a short task, then choose Create ticket below your message.", "Write a message",
    "#channel/" + channels[0].id, ".composer textarea");
}

export function setupGuide({ context, navigate, drawer, busy }) {
  const progress = document.querySelector("#guide-progress");
  const reopen = document.querySelector("#guide-reopen");
  reopen.innerHTML = icon("list");
  const bridge = window.webkit?.messageHandlers?.workngnGuide;
  let hidden = false;
  async function preference(action) {
    try {
      if (bridge) hidden = await bridge.postMessage(action);
      else {
        const key = "workngn.firstStepsHidden";
        if (action !== "read") localStorage.setItem(key, String(action === "hide"));
        hidden = localStorage.getItem(key) === "true";
      }
    } catch {
      // Storage may be disabled. Keep the choice for this window.
      if (action !== "read") hidden = action === "hide";
    }
    update();
  }
  function update() {
    if (!context.state) return;
    const guide = hidden || established(context.state) ? null : firstSteps(context.state);
    progress.hidden = !guide || guide.quiet;
    reopen.hidden = context.state.reviewAvailable || !progress.hidden;
    if (progress.hidden) return;
    progress.innerHTML = html`${icon("list")}<span>First steps</span> ${guide.count}/4`;
    progress.title = "First steps · " + guide.steps[guide.current][0];
    progress.setAttribute("aria-label", "First steps, " + guide.count + " of 4 complete");
  }
  const modal = document.createElement("dialog");
  modal.setAttribute("aria-labelledby", "first-steps-title");
  modal.setAttribute("aria-describedby", "first-steps-hint");
  function close() {
    if (!modal.open) return;
    modal.close();
    modal.remove();
  }
  modal.oncancel = event => { event.preventDefault(); close(); };
  function open(event) {
    if (busy() || document.querySelector("dialog[open]")) return;
    const guide = firstSteps(context.state);
    const origin = event.currentTarget;
    document.body.append(modal);
    modal.innerHTML = html`<div class="first-steps">
      <header><h2 id="first-steps-title">First steps</h2>
        <button class="icon-button" aria-label="Close guide">${icon("close")}</button></header>
      <ol>${guide.steps.map(([label, done], i) => html`
        <li aria-current="${i === guide.current ? "step" : "false"}">
          <span aria-hidden="true">${done ? "✓" : i + 1}</span>${label}
          ${done ? html`<span class="sr">Complete</span>` : ""}
        </li>`)}</ol>
      <p id="first-steps-hint">${guide.hint}</p>
      <button class="primary" autofocus>${guide.action} ${guide.route ? icon("arrow") : ""}</button>
      ${guide.quiet ? "" : html`<button class="guide-toggle">${hidden ? "Show progress in header" : "Move guide to sidebar"}</button>`}
    </div>`;
    const panel = modal.firstElementChild;
    panel.onkeydown = e => { if (e.key === "Escape") e.stopPropagation(); };
    panel.querySelector(".icon-button").onclick = close;
    panel.querySelector(".primary").onclick = () => {
      close();
      if (!guide.route) return;
      navigate(guide.route);
      if (guide.focus) document.querySelector(guide.focus)?.focus();
    };
    const toggle = panel.querySelector(".guide-toggle");
    if (toggle) toggle.onclick = async () => {
      close();
      drawer(false);
      await preference(hidden ? "show" : "hide");
      const target = hidden ? reopen : progress;
      (target.clientWidth ? target : document.querySelector("#menu")).focus();
      document.querySelector("#notice").textContent = hidden ? "Reopen First steps beside your name in navigation." : "First steps visible in header.";
    };
    origin.focus();
    modal.showModal();
  }
  progress.onclick = reopen.onclick = open;
  preference("read");
  return { update, close };
}
