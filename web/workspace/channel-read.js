import { html } from "./ui.js";

// A personal workspace has one author. Counts describe activity since a
// deliberate mark, including messages sent from this window.
export function newMessages(state) {
  const channels = new Map();
  if (state.reviewAvailable || !state.readThrough) return channels;
  for (const message of state.messages) {
    const id = message.channelID;
    if (state.readThrough[id] === message.id) channels.delete(id);
    else {
      if (!channels.has(id)) channels.set(id, []);
      channels.get(id).push(message);
    }
  }
  return channels;
}

export function messageRoute(message, via) {
  const route = message.parentID ? "#thread/" + message.parentID : "#channel/" + message.channelID;
  return route + "/" + message.id + "/" + via;
}

export function readBar(state, channel, target, catchup = false) {
  const messages = newMessages(state).get(channel.id);
  if (!messages) return "";
  const index = messages.indexOf(target);
  const replies = messages.filter(m => m.parentID);
  const jump = (message, label) => {
    return html`<a href="${messageRoute(message, catchup ? "catchup" : "new")}">${label}</a>`;
  };
  const next = messages[index + 1];
  const reply = messages.slice(index + 1).find(m => m.parentID);
  return html`<section class="channel-read" aria-label="New channel activity">
    <span><strong>${messages.length} new${replies.length ? " · " + replies.length + (replies.length === 1 ? " reply" : " replies") : ""}</strong>
      since marked read, including your posts</span>
    <div>${next ? jump(next, index < 0 ? "First new" : "Next new") : messages.length > 1 ? jump(messages[0], "First new") : ""}
      ${reply && reply !== next ? jump(reply, index < 0 ? "First new reply" : "Next new reply") : ""}
      <button type="button" data-mark-channel="${channel.id}" data-through="${messages.at(-1).id}">Mark channel read</button>
    </div>
  </section>`;
}

export function setupReadPosition({ view, request, render, error }) {
  view.addEventListener("click", async event => {
    const button = event.target.closest("[data-mark-channel]");
    if (!button || button.disabled) return;
    const { markChannel, through } = button.dataset;
    button.disabled = true;
    try {
      await request("/api/workspace/channels/" + markChannel + "/read", { through });
      const history = view.querySelector(".history");
      const keep = button.isConnected;
      const row = button.closest("[data-catchup]");
      const adjacent = row?.nextElementSibling || row?.previousElementSibling;
      const next = adjacent?.dataset.catchup;
      const top = history?.scrollTop;
      render(true);
      if (keep && row) {
        const target = id => view.querySelector('[data-catchup="' + id + '"] a');
        (target(markChannel) || target(next) || view.querySelector(".channel-summary a, .inbox-sections [aria-current]"))?.focus();
        document.querySelector("#notice").textContent = "Channel read position saved.";
      } else if (keep && history?.isConnected) {
        history.scrollTop = top;
        history.focus({ preventScroll: true });
        document.querySelector("#notice").textContent = "Channel read position saved.";
      }
    } catch (err) { error(err.message); }
    finally { button.disabled = false; }
  });
}
