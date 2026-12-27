// The operator compares this reference and chooses a local account in
// the terminal. Only the short-lived result is passed to the sign-in API.
export default async function identify() {
  const challenge = crypto.getRandomValues(new Uint8Array(32));
  const hash = new Uint8Array(await crypto.subtle.digest("SHA-256", challenge));
  const reference = Array.from(hash.slice(0, 8), b => b.toString(16).padStart(2, "0")).join("");
  const dialog = document.createElement("dialog");
  dialog.setAttribute("aria-labelledby", "stage-title");
  const panel = document.createElement("div");
  panel.className = "panel";
  const title = document.createElement("h2");
  title.id = "stage-title";
  title.textContent = "Approve in the local terminal";
  const hint = document.createElement("p");
  hint.textContent = "Match this reference within two minutes. Use only a disposable account and invented data.";
  const code = document.createElement("code");
  code.textContent = reference;
  const cancel = document.createElement("button");
  cancel.textContent = "Cancel sign-in";
  const control = new AbortController();
  function dismiss() {
    control.abort();
    dialog.close();
  }
  cancel.onclick = dismiss;
  dialog.oncancel = dismiss;
  window.addEventListener("pagehide", dismiss);
  panel.append(title, hint, code, cancel);
  dialog.append(panel);
  document.body.append(dialog);
  const view = document.getElementById("view");
  dialog.showModal();
  view.inert = true;
  try {
    const response = await fetch("/stage/pair", {
      method:"POST", mode:"same-origin", credentials:"omit", cache:"no-store", redirect:"error",
      headers:{"Content-Type":"application/octet-stream","X-Workngn-Pair":"1"},
      body:challenge, signal:AbortSignal.any([control.signal, AbortSignal.timeout(125000)])
    });
    if (!response.ok) throw Error();
    const data = await response.json();
    return dialog.open ? data.proof : null;
  } catch {
    if (dialog.open) {
      hint.textContent = "Approval was declined, unavailable or expired. Close this window and try again.";
      code.remove();
      cancel.textContent = "Close";
      await new Promise(resolve => control.signal.addEventListener("abort", resolve, {once:true}));
    }
    return null;
  } finally {
    window.removeEventListener("pagehide", dismiss);
    view.inert = false;
    dialog.close();
    dialog.remove();
  }
}
