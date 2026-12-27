import { html, icon } from "./ui.js";

const fold = text => text.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

// Keep the index local to the open dialog. Only include visible navigation labels.
export function destinations(state) {
  const projects = new Map(state.projects.map(p => [p.id, p.name]));
  const rows = [];
  function add(symbol, name, detail, route, agent) {
    rows.push({ symbol, name, detail, route, agent, key: fold((symbol === "hash" ? "#" : "") + name + " " + detail) });
  }
  add("inbox", "Inbox", "Workspace", "#inbox");
  add("agent", "Agents", "Directory", "#agents");
  for (const p of state.projects) add("project", p.name, "Project tickets", "#project/" + p.id);
  for (const c of state.channels) add("hash", c.name, projects.get(c.projectID), "#channel/" + c.id);
  for (const a of state.agents) add("agent", a.name, "Agent", "#agents", a.id);
  for (const t of state.items) add("ticket", t.title, "Ticket " + t.id + " · " + projects.get(t.projectID), "#item/" + t.id);
  return rows;
}

export function matches(rows, query) {
  const text = fold(query).trim();
  if (!text) return rows;
  const words = text.split(/\s+/);
  const found = rows.filter(row => words.every(word => row.key.includes(word)));
  return found.sort((a, b) => Number(b.key.startsWith(text)) - Number(a.key.startsWith(text)));
}

export function setupSwitcher({ context, navigate, agents, busy }) {
  const trigger = document.querySelector("#jump");
  const keys = navigator.platform.includes("Mac") ? "⇧⌘K" : "Ctrl ⇧K";
  trigger.innerHTML = html`${icon("search")}Switch to…<kbd aria-hidden="true">${keys}</kbd>`;

  let close;
  function open(origin) {
    if (!context.state || context.state.reviewAvailable || busy() || document.querySelector("dialog[open]")) return;
    const rows = destinations(context.state);
    const dialog = document.createElement("dialog");
    dialog.id = "switcher";
    dialog.setAttribute("aria-labelledby", "jump-title");
    dialog.innerHTML = html`<div class="jump-head">
      <h2 id="jump-title">Switch to</h2>
      <button class="icon-button" aria-label="Close switcher">${icon("close")}</button>
    </div>
    <div class="jump-field">${icon("search")}
      <input autofocus role="combobox" aria-label="Find a destination" aria-controls="jump-results"
        aria-expanded="true" aria-autocomplete="list" autocomplete="off" spellcheck="false"
        placeholder="Name or ticket ID">
    </div>
    <div id="jump-results" role="listbox" aria-label="Destinations"></div>
    <div class="jump-footer"><span role="status"></span><span>↑ ↓ Move · Enter Open · Esc Close</span></div>`;
    const input = dialog.querySelector("input");
    const list = dialog.querySelector("[role=listbox]");
    let results, index;

    function dismiss() {
      close = undefined;
      dialog.close();
      dialog.remove();
      if (origin.isConnected && origin !== document.body) origin.focus({ preventScroll: true });
      else (trigger.clientWidth ? trigger : document.querySelector("#menu")).focus();
    }
    function choose(row) {
      if (!row) return;
      dismiss();
      if (row.agent) agents.dataset.agentId = row.agent;
      navigate(row.route);
      if (row.agent) agents.querySelector(".agent-title")?.focus();
    }
    function highlight(next) {
      list.children[index]?.setAttribute("aria-selected", "false");
      index = next;
      const option = list.children[index];
      option.setAttribute("aria-selected", "true");
      input.setAttribute("aria-activedescendant", option.id);
      option.scrollIntoView({ block: "nearest" });
    }
    function update() {
      const found = matches(rows, input.value);
      results = found.slice(0, 50);
      list.innerHTML = html`${results.map((row, i) => html`<div role="option" id="jump-${i}" data-index="${i}" aria-selected="false"
        aria-label="${row.symbol === "hash" ? "Channel " : ""}${row.name}, ${row.detail}">
        ${icon(row.symbol)}<span>${row.name}</span><small>${row.detail}</small>
      </div>`)}`;
      list.scrollTop = 0;
      input.removeAttribute("aria-activedescendant");
      if (results.length) highlight(0);
      dialog.querySelector("[role=status]").textContent = !found.length ? "No matches. Try a name or ticket ID." :
        found.length > results.length ? "First 50 of " + found.length + ". Refine your search." :
        found.length + (found.length === 1 ? " result" : " results");
    }

    close = dismiss;
    dialog.querySelector("button").onclick = dismiss;
    dialog.oncancel = event => { event.preventDefault(); dismiss(); };
    dialog.onkeydown = event => {
      if (event.key === "Escape") event.stopPropagation();
      if (event.target !== input || event.isComposing || !results.length) return;
      if (event.key === "Enter") choose(results[index]);
      else if (event.key === "ArrowDown") highlight((index + 1) % results.length);
      else if (event.key === "ArrowUp") highlight((index + results.length - 1) % results.length);
      else return;
      event.preventDefault();
    };
    input.oninput = update;
    list.onclick = event => {
      const option = event.target.closest("[role=option]");
      if (option) choose(results[option.dataset.index]);
    };
    document.body.append(dialog);
    dialog.showModal();
    update();
  }

  trigger.onclick = () => open(trigger);
  document.addEventListener("keydown", event => {
    if (!event.isComposing && !event.altKey && event.shiftKey && (event.metaKey || event.ctrlKey) &&
        event.key.toLowerCase() === "k" && !trigger.hidden) {
      event.preventDefault();
      if (!event.repeat) open(document.activeElement);
    }
  });
  return () => close?.();
}
