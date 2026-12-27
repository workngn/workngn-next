import { html, icon, options } from "./ui.js";

const pageSize = 30;
const foldSpace = text => text.normalize().replace(/\s+/gu, " ").trim();
const inProject = (state, project) => state.channels.filter(c => c.projectID === project.id);

function snippet(text, match) {
  const start = Math.max(0, match.index - 62);
  const end = match.index + match[0].length;
  return html`${start ? "…" : ""}${text.slice(start, match.index)}<mark>${match[0]}</mark>${text.slice(end, end + 100)}${text.length > end + 100 ? "…" : ""}`;
}

// Read only posted messages from the selected project's channels. Private
// results, profile instructions and unsent drafts do not belong in search.
export function results(state, project, { query, channel, limit = pageSize }) {
  const phrase = foldSpace(query);
  if (!phrase) return html`<div class="empty">
    <span class="tile">${icon("search")}</span><h2>Find a conversation</h2>
    <p>Search posted messages and replies in this project.</p>
  </div>`;
  const channels = new Map(inProject(state, project).map(c => [c.id, c.name]));
  const pattern = new RegExp(phrase.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "iu");
  const links = [];
  let count = 0;
  for (let i = state.messages.length - 1; i >= 0; i--) {
    const message = state.messages[i];
    if (!channels.has(message.channelID) || (channel && message.channelID !== channel)) continue;
    const text = foldSpace(message.body);
    const match = pattern.exec(text);
    if (!match) continue;
    count++;
    if (count > limit) continue;
    const target = message.parentID ? "#thread/" + message.parentID : "#channel/" + message.channelID;
    const date = new Date(message.createdAt);
    links.push(html`<a class="message-hit" href="${target}/${message.id}">
      <span class="hit-info"><strong>#${channels.get(message.channelID)}</strong>
        ${message.parentID ? html`<span>${icon("thread")} Reply</span>` : ""}
        <time datetime="${message.createdAt}">${date.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}</time>
      </span>
      <span class="hit-text">${snippet(text, match)}</span>
    </a>`);
  }
  if (!count) return html`<div class="empty">
    <span class="tile">${icon("search")}</span><h2 role="status">No matching messages</h2>
    <p>Try a shorter phrase${channel ? " or search all channels" : ""}.</p>
  </div>`;
  return html`<p class="hit-count" role="status">${count} ${count === 1 ? "result" : "results"} · Newest first</p>
    ${links}${count > limit ? html`<button id="more-hits">Show more results</button>` : ""}`;
}

export function setupMessageSearch(view, context) {
  // Keep text out of navigation history, local storage and network requests.
  const searches = new Map();
  function screen(state, project) {
    const search = searches.get(project.id) ?? { query: "", channel: "" };
    const channels = Object.fromEntries(inProject(state, project).map(c => [c.id, "#" + c.name]));
    return html`<div class="message-search" data-project="${project.id}">
      <div role="search" aria-label="Project messages">
        <label><span class="sr">Search messages and replies</span>${icon("search")}
          <input id="message-search" type="search" maxlength="200" autocomplete="off" spellcheck="false"
            aria-describedby="message-keys" placeholder="Find messages and replies" value="${search.query}"></label>
        <select id="message-channel" aria-label="Filter by channel">${options({ "": "All channels", ...channels }, search.channel)}</select>
      </div>
      <p id="message-keys">Use ↑ and ↓ to move between results. Enter opens the message.</p>
      <div class="message-hits">${results(state, project, search)}</div>
    </div>`;
  }
  function update(more = false) {
    const panel = view.querySelector(".message-search");
    const project = context.state.projects.find(p => p.id === panel.dataset.project);
    const previous = panel.querySelectorAll(".message-hit").length;
    const search = {
      query: panel.querySelector("input").value, channel: panel.querySelector("select").value,
      limit: more ? previous + pageSize : pageSize,
    };
    searches.set(project.id, search);
    panel.querySelector(".message-hits").innerHTML = results(context.state, project, search);
    if (more) panel.querySelectorAll(".message-hit")[previous]?.focus();
  }
  view.addEventListener("input", event => {
    if (event.target.closest(".message-search")) update();
  });
  view.addEventListener("click", event => {
    if (event.target.id === "more-hits") update(true);
  });
  view.addEventListener("keydown", event => {
    if (!event.target.matches("#message-search, .message-hit") || event.isComposing ||
        event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) return;
    const hits = [...view.querySelectorAll(".message-hit")];
    const index = hits.indexOf(event.target);
    if (event.key === "Enter" && index < 0 && hits.length) {
      event.preventDefault();
      hits[0].click();
    } else if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      const next = index + (event.key === "ArrowDown" ? 1 : -1);
      if (next < 0) view.querySelector("#message-search").focus();
      else (hits[next] || view.querySelector("#more-hits"))?.focus();
    }
  });
  return screen;
}
