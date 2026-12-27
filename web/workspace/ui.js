// Only markup from this template tag can be interpolated without escaping.
class Markup {
  constructor(value) { this.value = value; }
  toString() { return this.value; }
}
function escape(value) {
  if (Array.isArray(value)) return value.map(escape).join("");
  if (value instanceof Markup) return value.value;
  return String(value ?? "").replaceAll("&", "&amp;").replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;").replaceAll('"', "&quot;").replaceAll("'", "&#39;");
}
export function html(parts, ...values) {
  return new Markup(parts.reduce((out, part, i) => out + part + escape(values[i]), ""));
}

const paths = {
  people: "M2 20a6 6 0 0 1 12 0M12 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0M16 5a3 3 0 0 1 0 6m1 3q5 0 5 6",
  inbox: "M3 12l3-8h12l3 8v8H3zM3 12h5l2 3h4l2-3h5",
  search: "M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 1 1 15 0ZM16 16l5 5",
  plus: "M5 12h14M12 5v14",
  menu: "M3 6h18M3 12h18M3 18h18",
  refresh: "M20 11a8 8 0 1 0-2 6m2-13v7h-7",
  hash: "M5 8h16M3 16h16M10 3 6 21M18 3l-4 18",
  agent: "M6 7h12q3 0 3 3v7q0 3-3 3H6q-3 0-3-3v-7q0-3 3-3ZM12 7V3M8 12v3m8-3v3M1 12v3m22-3v3",
  project: "M2 7q0-2 2-2h5l2 2h9q2 0 2 2v9q0 2-2 2H4q-2 0-2-2ZM2 10h20",
  code: "m7 7-5 5 5 5m10-10 5 5-5 5M14 4l-4 16",
  board: "M3 4h4v16H3zM10 4h4v11h-4zM17 4h4v14h-4z",
  list: "M4 6h1m4 0h11M4 12h1m4 0h11M4 18h1m4 0h11",
  ticket: "M5 4h14q2 0 2 2v4a2 2 0 0 0 0 4v4q0 2-2 2H5q-2 0-2-2v-4a2 2 0 0 0 0-4V6q0-2 2-2ZM8 12l3 3 5-6",
  thread: "M7 17H5q-2 0-2-2V6q0-2 2-2h14q2 0 2 2v9q0 2-2 2h-7l-5 4zM8 9h8m-8 4h4",
  send: "M3 3l19 9-19 9 3-9zM6 12h15",
  arrow: "M4 12h16m-6-6 6 6-6 6",
  back: "M20 12H4m6-6-6 6 6 6",
  close: "M5 5l14 14M19 5 5 19",
  person: "M5 21a7 7 0 0 1 14 0M16 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0",
};
export function icon(name) {
  return html`<svg class="glyph" aria-hidden="true" viewBox="0 0 24 24"><path d="${paths[name]}"/></svg>`;
}
export const statuses = { backlog: "Backlog", in_progress: "In progress", review: "Review", done: "Done" };
export const priorities = { low: "Low", normal: "Normal", high: "High", urgent: "Urgent" };
export function options(labels, current) {
  return Object.entries(labels).map(([value, label]) =>
    html`<option value="${value}" ${value === current ? "selected" : ""}>${label}</option>`);
}
export function badge(status) {
  return html`<span class="badge"><i class="dot ${status}"></i>${statuses[status]}</span>`;
}
