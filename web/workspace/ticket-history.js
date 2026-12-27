import { estimate } from "./estimates.js";
import { html, priorities, statuses } from "./ui.js";

const pageSize = 5;
const clock = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "medium" });

function changeText(state, { field, from, to }, created) {
  function assignee(id) {
    if (!id) return "Unassigned";
    if (id === state.user.id) return state.user.name;
    const agent = state.agents.find(a => a.id === id);
    return agent ? agent.name + " (" + agent.id + ")" : id;
  }
  const fields = {
    assigneeID: ["Assignment", assignee],
    status: ["Status", value => statuses[value]],
    storyPoints: ["Estimate", estimate],
    priority: ["Priority", value => priorities[value]],
  };
  if (!Object.hasOwn(fields, field)) return "";
  const [label, format] = fields[field];
  return html`<div><span>${label}</span> ${created ? format(to) : format(from) + " → " + format(to)}</div>`;
}

// Page boundaries refer to save order, so a concurrent append leaves older pages intact.
export function ticketHistory(state, id, before = 0) {
  const events = state.ticketActivity?.[id] || [];
  const end = before > 0 && before < events.length ? before : events.length;
  const start = Math.max(0, end - pageSize);
  const older = start > 0, newer = end < events.length;
  return html`<section class="ticket-history" data-ticket="${id}" data-before="${newer ? end : 0}" aria-labelledby="activity-title">
    <header><h3 id="activity-title" tabindex="-1">Activity</h3>
      ${older || newer ? html`<small>${events.length - end + 1}–${events.length - start} of ${events.length} · Newest first</small>` : ""}
    </header>
    ${events.length ? html`<ol>${events.slice(start, end).reverse().map(event => html`<li>
      <time datetime="${event.at}">${clock.format(new Date(event.at))}</time>
      <div>${event.created ? html`<strong>Ticket created</strong>` : ""}
        ${event.changes.map(change => changeText(state, change, event.created))}
      </div>
    </li>`)}</ol>` : html`<small>No recorded activity yet.</small>`}
    ${older || newer ? html`<div class="activity-pages">
      ${newer ? html`<button data-end="${end + pageSize}">Newer</button>` : ""}
      ${older ? html`<button data-end="${start}">Older</button>` : ""}
    </div>` : ""}
  </section>`;
}

export function setupTicketHistory(view, context) {
  view.addEventListener("click", event => {
    const button = event.target.closest(".ticket-history button[data-end]");
    if (!button) return;
    const panel = button.closest(".ticket-history");
    panel.outerHTML = ticketHistory(context.state, panel.dataset.ticket, Number(button.dataset.end));
    const heading = view.querySelector("#activity-title");
    heading.focus({ preventScroll: true });
    heading.scrollIntoView({ block: "nearest" });
  });
}
