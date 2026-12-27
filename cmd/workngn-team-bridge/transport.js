// Each window owns its own cookie jar and sign-in. Do not signal other
// windows or let this local page make network requests through WebKit.
class BroadcastChannel { postMessage() {} }
let sequence = 0;
async function fetch(path, options) {
  const transport = window.webkit.messageHandlers.workngnLocalTeam;
  const id = ++sequence;
  const cancel = () => transport.postMessage({ id, cancel: true }).catch(() => {});
  options.signal?.throwIfAborted();
  options.signal?.addEventListener("abort", cancel, { once: true });
  try {
    const body = path === "/stage/pair" ? btoa(String.fromCharCode(...options.body)) : options.body;
    const result = await transport.postMessage({ id, path, body, csrf: options.headers["X-Workngn-CSRF"] || "" });
    options.signal?.throwIfAborted();
    return new Response(result.body, { status: result.status });
  } finally {
    options.signal?.removeEventListener("abort", cancel);
  }
}
