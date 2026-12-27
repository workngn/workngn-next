import { setupGuide } from "./first-steps.js";
import { setupGoalRouting } from "./goal-routing.js";
import { setupSwitcher } from "./switcher.js";
import { setupSprints } from "./sprints.js";
import { setupProgress } from "./ticket-progress.js";
import { setupPlanner } from "./offline-planner.js";
import { setupFirstProject } from "./onboarding.js";
import { setupProjectViews } from "./project-views.js";
import { setupReadPosition } from "./channel-read.js";
import { setupLocalTeam } from "./team-setup.js";
import { setupGoalJobs } from "./goal-jobs.js";
import { setupPlans } from "./plans.js";
import { setupTicketHistory } from "./ticket-history.js";
import { setupReviews } from "./reviews.js";
import { inbox, inboxGroups } from "./inbox.js";
import { monitor } from "./task-monitor.js";
import { setupMessageSearch } from "./message-search.js";
import { watchWorkspace, updateHistory, preserveView } from "./live.js";
import { setupTriage } from "./triage.js";
import { desktopHandlers, hasDrafts } from "./desktop.js";
import { personalSession } from "./task-request.js";
import { setupTasks, taskPending } from "./tasks.js";
import { setupChecklists } from "./checklists.js";
import { setupHandoff } from "./handoff.js";
import { createFirstAgent, renderAgents } from "./agents.js";
import { conversation, details, dialogForm, sidebar, ticketResults, tickets, welcome } from "./screens.js";
import { html, icon } from "./ui.js";

const $ = selector => document.querySelector(selector);
const view = $("#view");
const agents = $("#agents-panel");
const modal = $("body > dialog");
const drafts = new Map();
const { exchange, takeConnection, changes } = personalSession(() => monitor.clear());
window.addEventListener("pagehide", () => monitor.clear());
let state, project, busy = false;
let board = false;

// A native mode switch replaces this WebView. Return only a warning flag,
// including drafts in other channels, never their contents.
if (desktopHandlers()) {
  setupLocalTeam(modal, drawer, desktopHandlers().team);
  window.workngnHasDrafts = () => hasDrafts({
    drafts, busy, pending: taskPending(), results: state?.taskResults,
    editing: $("dialog[open]"), assignment: $(".agent-assignment select")?.value,
  });
}

function error(message = "") {
  const container = modal.open ? $(".form-error") : $("#error");
  container.hidden = !message;
  container.textContent = message;
}

async function request(path, payload) {
  if (busy) throw new Error("Wait for the previous request to finish.");
  busy = true;
  $("#refresh").disabled = true;
  const viewButtons = view.querySelectorAll("[data-views]");
  viewButtons.forEach(button => button.disabled = true);
  try {
    const { next, createdID } = await exchange(path, payload);
    if (payload?.action === "preview") return next;
    state = next;
    return createdID;
  } catch (err) {
    if (err instanceof TypeError || err instanceof SyntaxError) {
      throw new Error("Cannot confirm the workspace state. Check the local app and refresh before retrying.");
    }
    throw err;
  } finally {
    busy = false;
    $("#refresh").disabled = false;
    viewButtons.forEach(button => button.disabled = false);
  }
}

async function refresh() {
  try {
    const opening = !state;
    await request("/api/workspace");
    // A keyboard user can move into the Inbox while Refresh is in flight.
    if (!opening && document.activeElement.closest(".inbox")) preserveView(() => render());
    else render(false, opening);
  } catch (err) {
    error(err.message);
  }
}
const context = {
  get state() { return state; },
  refresh,
  async post(path, values) {
    const id = await request(path, values);
    render();
    return id;
  },
};

const guide = setupGuide({ context, navigate, drawer, busy: () => busy });
const closeSwitcher = setupSwitcher({ context, navigate, agents, busy: () => busy });
const messageSearch = setupMessageSearch(view, context);
const filters = setupTriage(view, context, ticketResults);
setupPlanner({ view, modal, context, request, navigate, error });
setupSprints({ view, modal, context, error, blocked: () => busy });
setupProjectViews({ view, modal, context, filters, request, render, navigate, error });
setupPlans({ view, modal, context, error });
setupReadPosition({ view, request, render, error });
setupGoalRouting({ view, modal, context, error });
setupGoalJobs({ view, modal, context, exchange, error });
setupChecklists({ view, modal, context, request, error });
setupTicketHistory(view, context);
setupProgress({ view, modal, context, request, navigate, error, blocked: () => busy });
setupReviews({ view, agents, modal, context, error, drafts, request, render });
setupHandoff({ view, modal, context, request, error, blocked: () => busy });
const observeTask = setupTasks({ view, agents, navigate, modal, context, request, exchange, error, render, blocked: () => busy });

watchWorkspace({
  state: () => state, busy: () => busy, changes,
  apply(next) {
    state = next;
    render(true);
  },
});

function render(live = false, entering = false) {
  if (!state) return;
  monitor.reconcile(state);
  if (!live) error();
  let [page, id, layout, via] = location.hash.slice(1).split("/");
  if (!page || page === "start") {
    page = state.channels.length ? "channel" : "start";
    id = state.channels[0]?.id;
  }
  const root = page === "thread" && state.messages.find(m => m.id === id && !m.parentID);
  const channel = state.channels.find(c => c.id === (page === "channel" ? id : root?.channelID));
  const item = page === "item" && state.items.find(t => t.id === id);
  const current = state.projects.find(p => p.id === (page === "project" || page === "search" ? id : item?.projectID || channel?.projectID));
  project = current || state.projects.find(p => p.id === project?.id) || state.projects[0];

  guide.update();
  $("#jump").hidden = state.reviewAvailable;
  $("#open-search").hidden = !current || page === "search";
  if (current) $("#open-search").href = "#search/" + current.id;
  const groups = inboxGroups(state);
  $("#nav").innerHTML = sidebar(state, project, channel, page, groups.count);
  $("#user").textContent = state.user.name;
  view.hidden = page === "agents";
  agents.hidden = !view.hidden;
  let heading, body;
  if (page === "agents") {
    heading = "Agents";
    renderAgents(agents, context);
  } else if (page === "inbox") {
    heading = "Inbox";
    body = inbox(groups, id, state);
  } else if (page === "start") {
    heading = "Get started";
    body = welcome(state);
  } else if (channel) {
    heading = root ? "Thread" : "#" + channel.name;
    const target = layout && state.messages.find(m => m.id === layout && m.channelID === channel.id &&
      ((m.parentID || "") === (root?.id || "") || (via === "review" && m === root)));
    body = conversation(state, channel, root, drafts.get(root?.id || channel.id), target, via === "review" || via === "source" || via === "new", !state.reviewAvailable && via === "catchup");
  } else if (current && page === "search") {
    heading = "Search";
    body = messageSearch(state, current);
  } else if (current && page === "project") {
    if (layout) board = layout === "board";
    heading = layout === "goals" ? "Goals" : "Tickets";
    body = tickets(state, project, board, filters.get(project.id), layout === "goals" ? groups : null);
  } else if (item) {
    heading = item.id;
    const history = live && view.querySelector(".ticket-history");
    const before = history && history.dataset.ticket === id ? Number(history.dataset.before) : 0;
    body = details(state, project, item, board, before, layout === "task" && via === "goal");
  } else {
    heading = "Page unavailable";
    body = html`<div class="empty"><p>This page isn’t in the current workspace.</p><a href="#start">Open workspace</a></div>`;
  }
  $("#heading").innerHTML = current ? html`<a href="#project/${current.id}">${current.name}</a><span>/</span><strong>${heading}</strong>` : html`<strong>${heading}</strong>`;
  document.title = heading + " · Workngn";
  // A status poll should leave the stop button and review in reach.
  const sameTask = item && view.querySelector(".task")?.dataset.item === item.id;
  const sameGoals = page === "project" && layout === "goals" && view.querySelector(".goals") && !entering;
  const scroll = sameTask || sameGoals ? view.scrollTop : 0;
  const stopFocused = sameTask && document.activeElement.dataset.task === "cancel";
  if (!live || !updateHistory(view, body)) view.innerHTML = body || "";
  view.scrollTop = scroll;
  if (stopFocused) ($('[data-task="cancel"]') || $("#task-title"))?.focus();
  if (entering && page === "inbox" && id === "messages" && /^C-[1-9][0-9]*$/.test(layout)) {
    (view.querySelector('[data-catchup="' + layout + '"] a') || view.querySelector(".inbox-sections [aria-current]"))?.focus();
  }
  if (entering && page === "project" && layout === "goals" && /^WNG-[1-9][0-9]*$/.test(via)) {
    view.querySelector('[data-subtask="' + via + '"] a')?.focus();
  }
  if (entering && item && ["task", "handoff", "check", "review"].includes(layout)) {
    const target = document.getElementById(layout + "-title");
    if (target) {
      target.tabIndex = -1;
      target.focus({ preventScroll: true });
      target.scrollIntoView({ block: "start" });
    }
  }
  const history = $(".history");
  if (history) {
    const target = history.querySelector('[aria-current="location"]');
    if (!live && target) {
      target.focus({ preventScroll: true });
      target.scrollIntoView({ block: target.offsetHeight > history.clientHeight ? "start" : "center" });
    } else history.scrollTop = history.scrollHeight;
  }
  const starter = $(".welcome input");
  if (starter) {
    starter.value = drafts.get("project") || "";
    if (!state.reviewAvailable) setupFirstProject(starter);
  }
  observeTask();
}

function drawer(open) {
  document.body.classList.toggle("show-nav", open);
  $("#menu").setAttribute("aria-expanded", String(open));
  $("#shade").hidden = !open;
  $("#content").inert = open;
  if (open) {
    $("#close-nav").focus();
    $("#nav [aria-current]")?.scrollIntoView({ block: "nearest" });
  } else if ($("#rail").contains(document.activeElement)) $("#menu").focus();
}

function showForm(button) {
  const { action, id, status } = button.dataset;
  if (action === "cancel") {
    modal.close();
    return;
  }
  if (busy) return;
  drawer(false);
  modal.innerHTML = dialogForm(action, state, project, id, status);
  modal.showModal();
  modal.querySelector("input").focus();
}

async function save(form) {
  if (busy) return;
  const { kind, id, channel, parent, project: projectID } = form.dataset;
  const values = Object.fromEntries(new FormData(form));
  const path = { project: "projects", channel: "channels", message: "messages", ticket: "items", edit: "items/" + id }[kind];
  if (kind === "channel" || kind === "ticket") values.projectID = projectID;
  if (kind === "ticket" && id) values.messageID = id;
  if (kind === "message") Object.assign(values, { channelID: channel, parentID: parent });
  if (kind === "edit") {
    const previous = state.items.find(t => t.id === id);
    for (const field of Object.keys(values)) {
      if ((previous[field] ?? "") === values[field]) delete values[field];
    }
    if (!Object.keys(values).length) return modal.close();
    values.expectedAssigneeID = previous.assigneeID;
    values.expectedStatus = previous.status;
    values.expectedTitle = previous.title;
    values.expectedDescription = previous.description;
    values.expectedPriority = previous.priority;
    if (!state.reviewAvailable) values.expectedStoryPoints = previous.storyPoints ?? "";
  }
  error();
  const route = location.hash;
  const controls = Array.from(form.elements);
  controls.forEach(el => el.disabled = true);
  try {
    const created = await request("/api/workspace/" + path, values);
    if (kind === "message") drafts.delete(id);
    if (kind === "project" && !modal.open) drafts.delete("project");
    modal.close();
    $("#notice").textContent = kind === "message" ? "Message sent." : "Changes saved.";
    if (route !== location.hash) {
      render();
      return;
    }
    if (kind === "project") {
      navigate("#channel/" + state.channels.find(c => c.projectID === created).id);
      if (form.id === "first-project") $(".composer textarea")?.focus();
    } else if (kind === "channel") navigate("#channel/" + created);
    else if (kind === "ticket") navigate("#item/" + created);
    else {
      if (kind === "message" && route.split("/").length >= 3) {
        window.history.replaceState(null, "", route.split("/").slice(0, 2).join("/"));
      }
      render();
      $(kind === "message" ? ".composer textarea" : '[data-action="edit"]')?.focus();
    }
  } catch (err) {
    error(err.message);
  } finally {
    controls.forEach(el => el.disabled = false);
  }
}

$("#menu").innerHTML = icon("menu");
$("#open-search").innerHTML = icon("search");
$("#refresh").innerHTML = icon("refresh");
$("#menu").onclick = () => drawer(true);
$("#shade").onclick = $("#close-nav").onclick = () => drawer(false);
$("#refresh").onclick = refresh;
$(".skip").onclick = event => {
  event.preventDefault();
  $("#content").focus();
};
matchMedia("(max-width: 760px)").addEventListener("change", () => drawer(false));
modal.addEventListener("cancel", event => { if (busy) event.preventDefault(); });
document.addEventListener("click", event => {
  const link = event.target.closest('a[href^="#"]');
  if (link && !event.defaultPrevented && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey && event.button === 0) {
    event.preventDefault();
    navigate(link.dataset.activityTicket ? link.hash + "/task" : link.hash);
    return;
  }
  const firstAgent = event.target.closest("[data-first-agent]");
  if (firstAgent && !busy) createFirstAgent(context, firstAgent.dataset.firstAgent);
  const button = event.target.closest("button[data-action]");
  if (button) showForm(button);
});
document.addEventListener("submit", event => {
  if (!event.target.dataset.kind) return;
  event.preventDefault();
  save(event.target);
});
view.addEventListener("input", event => {
  const form = event.target.form;
  if (form) drafts.set(form.dataset.id || form.dataset.kind, event.target.value);
});
document.addEventListener("keydown", event => {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k" && !event.altKey && !event.shiftKey &&
      !event.isComposing && project && !$("dialog[open]")) {
    event.preventDefault();
    navigate("#search/" + project.id);
    $("#message-search")?.select();
    return;
  }
  if (event.key === "Escape" && !$("#shade").hidden) drawer(false);
  if (event.key === "Enter" && !event.shiftKey && !event.isComposing && event.target.matches(".composer textarea")) {
    event.preventDefault();
    event.target.form.requestSubmit();
  }
});
// Switch composers within the same click. A queued hashchange can otherwise
// leave the channel form accepting input after the user chose Reply.
function navigate(hash) {
  if (hash !== location.hash) window.history.pushState(null, "", hash);
  routeChanged();
}

function routeChanged() {
  guide.close();
  closeSwitcher();
  drawer(false);
  modal.close();
  render(false, true);
  if (!$(".message[aria-current]") && !view.contains(document.activeElement)) ($("#message-search") || $("#heading")).focus();
}
window.addEventListener("hashchange", () => {
  if (!takeConnection()) return routeChanged();
  // Pasting the private link in the same tab can change only the fragment.
  if (!busy) refresh();
  else error("Wait for the current request, then refresh to connect.");
});
refresh();
