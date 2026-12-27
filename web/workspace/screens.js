import { estimate } from "./estimates.js";
import { sprintPanel } from "./sprints.js";
import { progressControls } from "./ticket-progress.js";
import { firstMessage, firstProject, firstTicket } from "./onboarding.js";
import { newMessages, readBar } from "./channel-read.js";
import { goals } from "./goals.js";
import { taskIndex, taskLinks } from "./readiness.js";
import { planPanel } from "./plans.js";
import { ticketHistory } from "./ticket-history.js";
import { reviewPanel } from "./reviews.js";
import { monitor } from "./task-monitor.js";
import { matches, ticketControls } from "./triage.js";
import { taskPanel } from "./tasks.js";
import { handoffPanel } from "./handoff.js";
import { checklistPanel } from "./checklists.js";
import { badge, html, icon, options, priorities, statuses } from "./ui.js";

const agentName = (state, id) => {
  if (!id) return "Unassigned";
  if (id === state.user.id) return state.user.name;
  return state.agents.find(agent => agent.id === id)?.name ?? id;
};

export function sidebar(state, project, channel, page, inboxCount) {
  const activity = newMessages(state);
  const link = (href, symbol, name, active, count = 0) => html`<a href="${href}" ${active ? 'aria-current=page' : ''}>
    ${icon(symbol)}<span>${name}</span>${count ? html`<span class="channel-count">${count} new</span>` : ""}</a>`;
  const section = (name, action, label) => html`<div class="group-title">${name}
    <button class="icon-button" aria-label="${label}" title="${label}" data-action="${action}">${icon("plus")}</button></div>`;
  const navigation = html`
    ${!project ? link("#start", "project", "Get started", page === "start") : ""}
    <a href="#inbox" ${page === "inbox" ? "aria-current=page" : ""}>
      ${icon("inbox")}<span>Inbox</span>${inboxCount ? html`<span class="inbox-count">${inboxCount}</span>` : ""}
    </a>
    ${link("#agents", "agent", "Agents", page === "agents")}
    ${state.codex?.enabled ? html`<p class="codex-state">Codex · ${!state.codex.unlocked ? "Locked" :
      monitor.active(state).size ? "1 active" : state.codex.ready ? "Ready" : "Check sign-in"}</p>` : ""}
    ${state.reviewAvailable ? link("/", "code", "Code review", false) : ""}`;
  if (!project && page === "start" && !state.reviewAvailable) return navigation;
  return html`${navigation}
    ${section("Projects", "project", "New project")}
    ${state.projects.map(p => link("#project/" + p.id, "project", p.name,
      p === project && (page === "project" || page === "item")))}
    ${!project ? html`<button class="start-link" data-action="project">${icon("plus")}Create a project</button>` : html`
      ${section("Channels", "channel", "New channel")}
      <p class="group-name">${project.name}</p>
      ${link("#search/" + project.id, "search", "Search messages", page === "search")}
      ${state.channels.filter(c => c.projectID === project.id)
        .map(c => link("#channel/" + c.id, "hash", c.name, c === channel, activity.get(c.id)?.length))}`}
  `;
}

function nameField(kind) {
  return html`<label>${kind === "project" ? "Project" : "Channel"} name
    <input name="name" required maxlength="${kind === "project" ? 80 : 60}" autocomplete="off"
      placeholder="${kind === "project" ? "e.g. Website redesign" : "e.g. design"}"></label>`;
}

export function welcome(state = {}) {
  if (!state.reviewAvailable) return firstProject();
  return html`<div class="welcome"><div class="intro">
    <img alt="" src="/workspace/flow.svg" width="380" height="320">
    <div><p class="eyebrow">Welcome to Workngn</p>
      <h2>The all-in-one workspace for people and agents.</h2>
      <p>Start a project to open <strong>#general</strong>. Write a message, then turn it into a ticket for yourself or an agent.</p>
      <form data-kind="project">
        ${nameField("project")}
        <button type="submit" class="primary">Create project ${icon("arrow")}</button>
      </form>
      <p class="privacy">Works offline without an account. Use a trusted device. Local workspace data is unencrypted.</p>
    </div>
  </div></div>`;
}

function messageRow(state, message, inThread, target) {
  const shared = state.checklists?.find(c => c.replyID === message.id);
  const result = state.taskResults?.find(r => r.replyID === message.id);
  const external = state.handoffs?.find(r => r.replyID === message.id);
  const review = state.reviews?.find(row => row.replyID === message.id);
  const progress = state.progress?.find(p => p.replyID === message.id);
  const ticketID = progress?.itemID || shared?.input.item.id || result?.itemID || external?.itemID || review?.itemID;
  const ticket = state.items.find(item => ticketID ? item.id === ticketID : item.messageID === message.id);
  const count = state.messages.filter(reply => reply.parentID === message.id).length;
  const date = new Date(message.createdAt);
  return html`<article class="message" id="message-${message.id}" tabindex="-1"
    ${target === message ? html`aria-current="location"` : ""}>
    <span class="avatar" aria-hidden="true">${state.user.name.slice(0, 1)}</span>
    <div><strong>${state.user.name}</strong>
      <time datetime="${message.createdAt}">${date.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}</time>
      <p>${message.body}</p>
      <div class="row-actions">
        ${inThread ? "" : html`<a href="#thread/${message.id}">${icon("thread")}
          ${count ? count + (count === 1 ? " reply" : " replies") : "Reply in thread"}</a>`}
        ${ticket ? html`<a href="#item/${ticket.id}" class="linked">${icon("ticket")}${progress ? "Open " + ticket.id : ticket.id + " · " + statuses[ticket.status]}</a>` :
          html`<button data-action="ticket" data-id="${message.id}">${icon("ticket")}Create ticket</button>`}
      </div>
    </div>
  </article>`;
}

export function conversation(state, channel, root, draft, target, fromReview = false, catchup = false) {
  const messages = state.messages.filter(m => m.channelID === channel.id && (m.parentID || "") === (root?.id || ""));
  const label = root ? "Reply in thread" : "Message #" + channel.name;
  return html`<div class="conversation">
    ${catchup ? html`<a href="#inbox/messages/${channel.id}" class="back">${icon("back")}Back to messages</a>` :
      target && !fromReview ? html`<a href="#search/${channel.projectID}" class="back">${icon("back")}Back to results</a>` :
      root ? html`<a href="#channel/${channel.id}" class="back">${icon("back")}Back to #${channel.name}</a>` : ""}
    ${readBar(state, channel, target, catchup)}
    <div class="history" role="region" tabindex="0" aria-label="Messages">
      ${root ? html`${messageRow(state, root, true, target)}<h2 class="divider">${messages.length} ${messages.length === 1 ? "reply" : "replies"}</h2>` :
        !messages.length && !state.reviewAvailable ? firstMessage(channel, state.items.findLast(item => item.projectID === channel.projectID)) : html`<div class="channel-intro">
          <span class="tile">${icon("hash")}</span>
          <h2>${messages.length ? "#" + channel.name : "Start a conversation"}</h2>
          <p>${messages.length ? "This is the beginning of #" + channel.name + "." :
            "Post an idea or a task in #" + channel.name + ". You can start a thread or create a ticket from any message."}</p>
        </div>`}
      ${messages.map(m => messageRow(state, m, !!root, target))}
    </div>
    <form class="composer" data-kind="message" data-id="${root?.id || channel.id}" data-channel="${channel.id}" data-parent="${root?.id}">
      <textarea name="body" rows="2" maxlength="16000" required aria-label="${label}" placeholder="${label}">${draft}</textarea>
      <div><small>Shift + Enter for a new line</small><button type="submit" class="primary">${root ? "Reply" : "Send"}${icon("send")}</button></div>
    </form>
  </div>`;
}

function ticketRow(state, item, tasks) {
  const row = html`<a class="ticket" href="#item/${item.id}">
    <span class="number">${item.id}</span>
    <strong>${item.title}${item.storyPoints ? html` <small>· ${estimate(item.storyPoints)}</small>` : ""}</strong>
    ${badge(item.status)}
    <span class="priority ${item.priority}">${priorities[item.priority]}</span>
    <span class="owner">${icon(item.assigneeID && item.assigneeID !== state.user.id ? "agent" : "person")}${agentName(state, item.assigneeID)}</span>
  </a>`;
  const task = tasks.get(item.id);
  return task ? html`<div class="subtask">${row}${taskLinks(item.id, task)}</div>` : row;
}

export function tickets(state, project, board, filters = {}, goalGroups) {
  const items = state.items.filter(t => t.projectID === project.id);
  const tasks = taskIndex(state);
  const toolbar = html`<div class="toolbar">
      <div role="group" aria-label="Ticket layout">
        <a href="#project/${project.id}/list" ${!board && !goalGroups ? "aria-current=page" : ""}>${icon("list")}List</a>
        <a href="#project/${project.id}/board" ${board ? "aria-current=page" : ""}>${icon("board")}Board</a>
        <a href="#project/${project.id}/goals" ${goalGroups ? "aria-current=page" : ""}>${icon("ticket")}Goals</a>
      </div>
      <button class="primary" data-action="ticket">${icon("plus")}New ticket</button>
    </div>`;
  if (goalGroups) return html`<div class="tickets" data-project="${project.id}" data-layout="goals">
    ${toolbar}${goals(state, project.id, tasks, goalGroups)}</div>`;
  const visible = items.filter(item => matches(item, filters, tasks));
  return html`<div class="tickets" data-project="${project.id}" data-layout="${board ? "board" : "list"}">
    ${toolbar}
    ${sprintPanel(state, project.id, items)}
    ${ticketControls(state, project.id, filters, visible.length, items.length)}
    <div class="ticket-results">${!items.length && !board ? emptyList(state, project) :
      ticketResults(state, visible, board, tasks, filters, !items.length)}</div>
  </div>`;
}

function emptyList(state, project) {
  const channel = state.channels.find(c => c.projectID === project.id);
  if (!state.reviewAvailable) return firstTicket(channel);
  return html`<div class="empty"><span class="tile">${icon("ticket")}</span><h2>No tickets yet</h2>
    <p>Create a ticket here or start with a message.</p>
    <a class="back" href="#channel/${channel?.id}">Open conversation ${icon("arrow")}</a>
  </div>`;
}

export function ticketResults(state, items, board, tasks, filters, emptyProject = false) {
  if (!items.length && !emptyProject) {
    if (filters.goal) {
      const goal = state.items.find(t => t.id === filters.goal);
      return html`<div class="empty no-matches"><span class="tile">${icon("search")}</span>
        <h2>No matching subtasks</h2>
        <p>No subtasks for ${goal.id} · ${goal.title} match all the selected filters.</p>
        <button type="button" id="ticket-show-goal">Show all subtasks for ${goal.id}</button></div>`;
    }
    return html`<div class="empty no-matches"><span class="tile">${icon("search")}</span>
      <h2>No matching tickets</h2><p>${filters.dependency ?
        "Only subtasks match a dependency filter. Set Dependencies to Any or clear the filters." :
        "Change your search or clear the filters."}</p></div>`;
  }
  return board ? html`<div class="board">
      ${Object.keys(statuses).map(status => {
        const column = items.filter(t => t.status === status);
        return html`<section><h2>${badge(status)}<span class="count">${column.length}</span></h2>
          ${column.map(item => ticketRow(state, item, tasks))}
          <button data-action="ticket" data-status="${status}" aria-label="Add ticket to ${statuses[status]}">${icon("plus")}Add ticket</button>
        </section>`;
      })}
    </div>` : html`<div class="list">
      <div class="columns" aria-hidden="true"><span>ID</span><span>Title</span><span>Status</span><span>Priority</span><span>Assigned to</span></div>
      ${items.map(item => ticketRow(state, item, tasks))}</div>`;
}

export function details(state, project, item, board, before, fromGoal) {
  const source = state.messages.find(m => m.id === item.messageID);
  const channel = source && state.channels.find(c => c.id === source.channelID);
  return html`<article class="detail">
    <a href="#project/${project.id}/${board ? "board" : "list"}" class="back">${icon("back")}${project.name}</a>
    <div class="detail-top"><span class="number">${item.id}</span><button data-action="edit" data-id="${item.id}">Edit ticket</button></div>
    <h2>${item.title}</h2>
    <dl>
      <div><dt>Status</dt><dd>${badge(item.status)}</dd></div>
      <div><dt>Priority</dt><dd class="priority ${item.priority}">${priorities[item.priority]}</dd></div>
      ${state.reviewAvailable ? "" : html`<div><dt>Story points</dt><dd>${item.storyPoints || "Unestimated"}</dd></div>`}
      <div><dt>Assigned to</dt><dd id="ticket-assignee-name" tabindex="-1">${agentName(state, item.assigneeID)}</dd></div>
    </dl>
    ${!state.reviewAvailable && !state.agents.length && !item.assigneeID && item.status !== "done" ?
      html`<button data-first-agent="${item.id}">${icon("agent")}Create and assign an agent…</button>` : ""}
    <h3>Description</h3><p>${item.description || "No description yet."}</p>
    ${source ? html`<h3>Original message</h3><blockquote>${source.body}</blockquote>
      <a class="back" href="#thread/${source.parentID ? source.parentID + "/" + source.id + "/source" : source.id}">Open thread in #${channel.name} ${icon("arrow")}</a>` : ""}
    ${progressControls(state, item, source)}
    ${planPanel(state, item)}
    ${ticketHistory(state, item.id, before)}
    ${reviewPanel(state, item)}
    ${taskPanel(state, item, source, fromGoal)}
    ${handoffPanel(state, item, source)}
    ${source ? checklistPanel(state, item, source) : ""}
  </article>`;
}

export function dialogForm(kind, state, project, id, status) {
  const item = kind === "edit" && state.items.find(t => t.id === id);
  const source = kind === "ticket" && state.messages.find(m => m.id === id);
  const names = { project: "New project", channel: "New channel", ticket: "New ticket", edit: "Edit ticket" };
  const actions = { project: "Create project", channel: "Create channel", ticket: "Create ticket", edit: "Save changes" };
  const agents = Object.fromEntries(state.agents.map(a => [a.id, a.name + " (agent)"]));
  return html`<form data-kind="${kind}" data-id="${id}" data-project="${project?.id}">
    <div class="modal-top">
      <h2 id="dialog-title">${names[kind]}</h2>
      <button type="button" class="icon-button" data-action="cancel" aria-label="Close">${icon("close")}</button>
    </div>
    <p>${kind === "project" ? "Includes a #general channel and a ticket board." : project.name}</p>
    ${kind === "project" || kind === "channel" ? nameField(kind) : html`
      ${source ? html`<blockquote>${source.body}</blockquote>` : ""}
      <label>Title<input name="title" required maxlength="200" value="${item?.title ?? (source ? Array.from(source.body.trim().split(/\r?\n/)[0].replaceAll("\t", " ")).slice(0, 200).join("") : "")}"></label>
      <label>Description<textarea name="description" rows="3" maxlength="16000">${item?.description}</textarea></label>
      <div class="choices">
        <label>Status<select name="status">${options(statuses, item?.status || status || "backlog")}</select></label>
        <label>Priority<select name="priority">${options(priorities, item?.priority || "normal")}</select></label>
      </div>
      ${state.reviewAvailable ? "" : html`<label>Story points (optional)<input name="storyPoints" inputmode="numeric" pattern="0|[1-9][0-9]{0,2}" title="Enter a whole number from 0 to 999" placeholder="Unestimated" value="${item?.storyPoints}"></label>`}
      <label>Assigned to<select name="assigneeID">${options({ "": "Unassigned", [state.user.id]: state.user.name, ...agents }, item?.assigneeID || "")}</select></label>
      <small>Assigning a ticket records ownership. It never starts an agent.</small>
    `}
    <div class="form-error" role="alert" hidden></div>
    <div class="modal-actions"><button type="button" data-action="cancel">Cancel</button>
      <button type="submit" class="primary">${actions[kind]}</button></div>
  </form>`;
}
