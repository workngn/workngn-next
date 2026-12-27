// Only a changed revision needs a full snapshot. Keep the previous page intact
// while someone edits a dialog, selects text or waits for a local write.
export function watchWorkspace({ state, busy, changes, apply }) {
  let revision, pending = false, timer, failures = 0;
  const banner = document.querySelector("#sync-status");
  function paused() {
    const selection = document.getSelection();
    return document.hidden || busy() || !state() || document.querySelector("dialog[open]") ||
      document.querySelector(".welcome input")?.value ||
      (selection && !selection.isCollapsed && !document.activeElement.matches("textarea, input"));
  }
  async function check() {
    if (pending) return;
    clearTimeout(timer);
    if (document.hidden) return;
    pending = true;
    try {
      if (busy() || !state()) return;
      const before = state();
      const result = await changes(revision, () => !paused() && before === state());
      failures = 0;
      banner.hidden = true;
      if (!result || paused() || before !== state()) return;
      if (JSON.stringify(before) !== JSON.stringify(result.next)) {
        preserveView(() => apply(result.next));
        document.querySelector("#notice").textContent = "Workspace updated.";
      }
      revision = result.revision;
    } catch (err) {
      if (err.name === "WorkspaceChanged" || ++failures >= 2) {
        banner.textContent = err.name === "WorkspaceChanged" ? err.message :
          "Live updates paused. Keep this window open while Workngn reconnects.";
        banner.hidden = false;
      }
    } finally {
      pending = false;
      if (!document.hidden) timer = setTimeout(check, failures ? 5000 : 1800);
    }
  }
  document.addEventListener("visibilitychange", check);
  timer = setTimeout(check, 1800);
}

export function preserveView(apply) {
  const focused = document.activeElement;
  const links = "a, button, summary, input, select, [tabindex]";
  const range = focused.matches("input") && focused.selectionStart != null
    ? [focused.selectionStart, focused.selectionEnd, focused.selectionDirection] : null;
  const selector = "#view, #nav, #agents-panel, .agent-list, .history";
  const scroll = [...document.querySelectorAll(selector)].map(el => ({
    selector: el.id ? "#" + el.id : "." + el.classList[0],
    bottom: el.matches(".history") && el.scrollHeight - el.clientHeight - el.scrollTop < 4,
    top: el.scrollTop,
  }));
  const selected = document.querySelector(".agent-assignment select")?.value;
  const open = [...document.querySelectorAll("details")].map(el => el.open);
  apply();
  document.querySelectorAll("details").forEach((el, i) => { el.open = !!open[i]; });
  const select = document.querySelector(".agent-assignment select");
  if (select && selected) {
    select.value = selected;
    select.dispatchEvent(new Event("change"));
  }
  if (!focused.isConnected) {
    const same = [...document.querySelectorAll(links)].find(el =>
      el.tagName === focused.tagName && el.id === focused.id &&
      el.getAttribute("href") === focused.getAttribute("href") &&
      JSON.stringify(el.dataset) === JSON.stringify(focused.dataset) &&
      (el.id || el.matches("a, select") || Object.keys(el.dataset).length || el.textContent === focused.textContent));
    (same || document.querySelector("#heading")).focus({ preventScroll: true });
    if (same && range) same.setSelectionRange(...range);
  }
  for (const place of scroll) {
    const el = document.querySelector(place.selector);
    if (el) el.scrollTop = place.bottom ? el.scrollHeight : place.top;
  }
}

// Keep the actual composer node, including its undo stack, IME state,
// selection and scroll. Only the message history changes on this route.
export function updateHistory(view, body) {
  const composer = view.querySelector(".composer");
  if (!composer) return false;
  const template = document.createElement("template");
  template.innerHTML = body;
  const next = template.content.querySelector(".composer");
  if (next?.dataset.id !== composer.dataset.id) return false;
  const history = view.querySelector(".history");
  const incoming = template.content.querySelector(".history");
  const previous = view.querySelector(".channel-read");
  const bar = template.content.querySelector(".channel-read");
  if (!bar) previous?.remove();
  else if (!previous) history.before(bar);
  else if (!previous.isEqualNode(bar)) previous.replaceWith(bar);
  if (!history.isEqualNode(incoming)) history.replaceChildren(...incoming.childNodes);
  return true;
}
