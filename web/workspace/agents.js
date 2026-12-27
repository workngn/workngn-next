import { taskIndex, taskLinks } from "./readiness.js";
import { canRequest, sessionNote } from "./request-limit.js";
import { reviewActivity } from "./reviews.js";
import { taskActivity } from "./task-monitor.js";
import { desktopHandlers } from "./desktop.js";
import { statuses } from "./ui.js";

const providers = { demo: "Local demo", codex: "Codex", claude: "Claude" };

function node(tag, className, ...children) {
  const el = document.createElement(tag);
  el.className = className;
  el.append(...children);
  return el;
}

function button(text, action, className = "") {
  const el = node("button", className, text);
  el.type = "button";
  el.addEventListener("click", action);
  return el;
}

function avatar(agent) {
  const letters = agent.name.trim().split(/\s+/).slice(0, 2).map(part => [...part][0]).join("");
  const icon = node("span", "agent-avatar " + agent.provider, letters.toUpperCase());
  icon.setAttribute("aria-hidden", "true");
  return icon;
}

function field(label, input, name, value, maxLength, placeholder) {
  input.name = name;
  input.value = value ?? "";
  input.required = name !== "instructions";
  if (maxLength) input.maxLength = maxLength;
  if (placeholder) input.placeholder = placeholder;
  return node("label", "agent-field", label, input);
}

export function createFirstAgent(context, itemID) {
  const { agents, items, reviewAvailable } = context.state;
  const item = items.find(t => t.id === itemID);
  if (reviewAvailable || agents.length || !item || item.assigneeID || item.status === "done") return;
  editor(document.body, context, null, item);
}

function editor(panel, context, agent, ticket) {
  const heading = node("h2", "", agent ? "Edit agent" : "New agent");
  heading.id = "agent-editor-title";
  const dialog = node("dialog", "agent-editor");
  dialog.setAttribute("aria-labelledby", heading.id);
  const provider = document.createElement("select");
  for (const [value, title] of Object.entries(providers)) provider.add(new Option(title, value));
  const error = node("p", "agent-error");
  error.setAttribute("role", "alert");
  const save = node("button", "primary", agent ? "Save changes" : "Create agent");
  if (ticket) {
    heading.textContent = "New agent for " + ticket.id;
    save.textContent = "Create and assign";
    provider.prepend(new Option("Choose a tool", ""));
    for (const option of provider.options) {
      if (option.value) option.text += option.value === "codex" ? " · Approval required" : " · Assignment only";
    }
    error.className = "form-error";
    error.hidden = true;
  }
  const cancel = button("Cancel", () => dialog.close());
  const form = node("form", "", heading,
    field("Name", document.createElement("input"), "name", agent?.name, 80, "e.g. Ada"),
    field("Role", document.createElement("input"), "role", agent?.role, 120, "e.g. Code reviewer"),
    field("Preferred tool", provider, "provider", ticket ? "" : agent?.provider ?? "demo"),
    field("Instructions (optional)", document.createElement("textarea"), "instructions",
      agent?.instructions, 8000, "What should this agent focus on? Leave out credentials and private information."),
    node("p", "agent-muted", "This saves a local profile. Choosing a tool does not connect an account or run tickets."),
    error, node("div", ticket ? "modal-actions" : "agent-buttons", cancel, save));
  if (ticket) {
    heading.after(node("p", "", ticket.title));
    form.className = "check-form";
  }
  dialog.append(form);
  panel.append(dialog);
  dialog.addEventListener("close", () => dialog.remove());
  dialog.addEventListener("cancel", event => { if (cancel.disabled) event.preventDefault(); });
  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (save.disabled) return;
    const values = Object.fromEntries(new FormData(form));
    if (!values.name.trim() || !values.role.trim()) {
      error.hidden = false;
      error.textContent = "Enter a name and role.";
      return;
    }
    const controls = [...form.elements];
    controls.forEach(el => el.disabled = true);
    let created = false;
    try {
      if (agent) {
        values.expectedName = agent.name;
        values.expectedRole = agent.role;
        values.expectedProvider = agent.provider;
        values.expectedInstructions = agent.instructions;
      }
      const path = "/api/workspace/agents" + (agent ? "/" + encodeURIComponent(agent.id) : "");
      const id = await context.post(path, values);
      if (ticket) {
        created = true;
        if (!id) throw new Error("Check the agent directory.");
        await context.post("/api/workspace/items/" + encodeURIComponent(ticket.id), {
          assigneeID: id, expectedAssigneeID: "", expectedStatus: ticket.status,
          expectedTitle: ticket.title, expectedDescription: ticket.description, expectedPriority: ticket.priority,
        });
        dialog.close();
        if (location.hash === "#item/" + ticket.id) {
          document.querySelector("#ticket-assignee-name")?.focus();
          document.querySelector("#notice").textContent = "Agent assigned. No task started.";
        }
        return;
      }
      dialog.close();
      if (!agent && id && !panel.hidden) {
        panel.dataset.agentId = id;
        renderAgents(panel, context);
      }
      panel.querySelector(".agent-title")?.focus();
    } catch (err) {
      error.hidden = false;
      if (created) {
        // The two writes are independent. Never resubmit the profile on a conflict.
        error.textContent = "Agent saved. Assignment unconfirmed. " + err.message +
          " Refresh and check Assigned to. Use Edit ticket to choose the saved agent.";
        save.hidden = true;
        cancel.textContent = "Close";
        cancel.disabled = false;
        cancel.focus();
      } else {
        controls.forEach(el => el.disabled = false);
        error.textContent = err.message;
      }
    }
  });
  dialog.showModal();
}

// A successful write replaces the directory. Keep the user's new position
// if they moved to another control or agent while the request was pending.
function restoreAgentFocus(panel, previous) {
  if (previous.isConnected || document.activeElement !== document.body) return;
  const controls = previous.matches("a") ? document.links : panel.querySelectorAll("button, select, .agent-title");
  const replacement = [...controls].find(el =>
    el.tagName === previous.tagName && el.className === previous.className &&
    el.dataset.agent === previous.dataset.agent && el.href === previous.href &&
    (!el.matches("button") || el.textContent === previous.textContent));
  replacement?.focus();
}

function assignment(panel, context, agent, available) {
  const select = document.createElement("select");
  select.add(new Option("Choose an unassigned ticket", ""));
  for (const item of available) select.add(new Option(item.id + " · " + item.title, item.id));
  select.setAttribute("aria-label", "Unassigned ticket");
  const assign = node("button", "", "Assign");
  const error = node("p", "agent-error");
  error.setAttribute("role", "alert");
  const form = node("form", "agent-assignment", select, assign, error);
  assign.disabled = true;
  select.addEventListener("change", () => { assign.disabled = !select.value; });
  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (assign.disabled || !select.value) return;
    assign.disabled = select.disabled = true;
    let moved;
    const remember = event => { moved = event.target; };
    document.addEventListener("focusin", remember);
    try {
      const item = available.find(item => item.id === select.value);
      await context.post("/api/workspace/items/" + encodeURIComponent(item.id), {
        assigneeID: agent.id, expectedAssigneeID: "", expectedStatus: item.status
      });
      if (panel.hidden) return;
      if (moved) {
        restoreAgentFocus(panel, moved);
      } else if (panel.dataset.agentId === agent.id) {
        panel.querySelector(`.agent-ticket[href="#item/${encodeURIComponent(item.id)}"]`)?.focus({ focusVisible: true });
      }
    } catch (err) {
      error.textContent = err.message;
      assign.disabled = select.disabled = false;
    } finally {
      document.removeEventListener("focusin", remember);
    }
  });
  return form;
}

function detail(panel, context, agent, items) {
  const heading = node("h2", "agent-title", agent.name);
  heading.tabIndex = -1;
  const canRun = agent.provider === "codex" && !context.state.reviewAvailable;
  const section = node("section", "agent-profile",
    node("div", "agent-heading", avatar(agent),
      node("div", "", heading, node("p", "agent-muted", agent.role)),
      button("Edit", () => editor(panel, context, agent))),
    node("p", "agent-tool", providers[agent.provider], node("span", "", canRun ? "Approval required" : "Assignment only")),
    node("p", "agent-muted", canRun ?
      "Open an assigned ticket to prepare a text request. Each run requires an unlocked Codex profile and your approval." :
      "This profile tracks assignments. Assigning a ticket never starts a run."),
    node("h3", "", "Instructions"),
    node("p", agent.instructions ? "agent-instructions" : "agent-muted", agent.instructions || "No instructions yet."),
    node("h3", "", "Assigned tickets"));
  const assigned = items.filter(item => item.assigneeID === agent.id);
  const available = items.filter(item => !item.assigneeID && item.status !== "done");
  if (assigned.length) {
    const counts = Object.entries(statuses).map(([status, label]) => {
      const count = assigned.filter(item => item.status === status).length;
      return count ? count + " " + label.toLowerCase() : "";
    });
    section.append(node("p", "agent-muted", counts.filter(Boolean).join(" · ")));
  }
  if (available.length) section.append(assignment(panel, context, agent, available));
  if (!assigned.length) {
    section.append(node("p", "agent-muted", available.length ? "No tickets assigned." :
      "No tickets assigned. Create a ticket or change its assignee in Tickets."));
  }
  const tasks = taskIndex(context.state);
  for (const item of assigned) {
    const link = node("a", "agent-ticket", node("span", "agent-muted", item.id),
      node("span", "", item.title), node("span", "agent-status " + item.status, statuses[item.status]));
    link.href = "#item/" + encodeURIComponent(item.id);
    section.append(link);
    const task = tasks.get(item.id);
    if (task) link.insertAdjacentHTML("afterend", taskLinks(item.id, task));
  }
  return section;
}

function desktopSetup(setup, codex) {
  const enabled = codex?.enabled;
  const title = !enabled ? "Offline mode" : codex.unlocked && codex.ready ? (canRequest(codex) ? "Codex ready" : "Codex connected") : "Check Codex connection";
  const explanation = enabled
    ? [sessionNote(codex), "Each text request needs your approval. Switching modes restarts the workspace."].filter(Boolean).join(" ")
    : "Projects and checklists work offline. Optional Codex setup uses a dedicated ChatGPT profile. Runs require approval and may incur charges.";
  const status = node("p", "agent-muted", explanation);
  status.setAttribute("role", "status");
  const open = button(enabled ? "Manage Codex" : "Set up Codex", async event => {
    if (!event.isTrusted || open.disabled) return;
    open.disabled = true;
    try {
      const shown = await setup.postMessage({ action: "open" });
      if (shown !== true) throw new Error();
      status.textContent = explanation;
    } catch {
      status.textContent = "Could not open setup. Use the Mac app menu to try again.";
    } finally {
      open.disabled = false;
    }
  });
  open.id = "desktop-setup";
  return node("section", "desktop-connection", node("div", "", node("h3", "", title), status), open);
}

export function renderAgents(panel, context) {
  const { agents, items } = context.state;
  const create = button("New agent", () => editor(panel, context), "primary");
  const header = node("div", "agent-toolbar", node("h2", "", "Directory"), create);
  const desktop = desktopHandlers();
  const top = desktop ? [header, desktopSetup(desktop.setup, context.state.codex)] : [header];
  const activity = context.state.reviewAvailable ? reviewActivity(context.state) : taskActivity(context.state);
  if (activity) {
    const template = document.createElement("template");
    template.innerHTML = activity;
    top.push(template.content);
  }
  if (!agents?.length) {
    panel.replaceChildren(...top, node("section", "agent-empty",
      node("h3", "", "Give your first agent a role"),
      node("p", "agent-muted", "Save instructions and assign tickets to a local profile. No account or provider request is needed.")));
    return;
  }
  const current = agents.find(agent => agent.id === panel.dataset.agentId) || agents[0];
  panel.dataset.agentId = current.id;
  const list = node("nav", "agent-list");
  list.setAttribute("aria-label", "Agent directory");
  for (const agent of agents) {
    const entry = button("", () => {
      panel.dataset.agentId = agent.id;
      renderAgents(panel, context);
      panel.querySelector(".agent-title").focus();
    }, "agent-entry");
    entry.dataset.agent = agent.id;
    entry.append(avatar(agent), node("span", "", node("strong", "", agent.name), node("span", "agent-muted", agent.role)));
    if (current === agent) entry.setAttribute("aria-current", "true");
    list.append(entry);
  }
  panel.replaceChildren(...top, node("div", "agent-layout", list, detail(panel, context, current, items ?? [])));
}
