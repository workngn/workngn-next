const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const source = fs.readFileSync(path.join(__dirname, "..", "disclosure.js"), "utf8");
const matches = vm.runInNewContext(source + "\nmatchingRequest");

const ticket = {
  id: "WNG-1", title: "Fix a message", description: "Show a clearer message.",
  edit: true, path: "ui.js", base: "a".repeat(40), blob: "b".repeat(40)
};
const content = 'const message = "<img src=x> & text";\n';
const payload = {
  TicketID: ticket.id, Title: ticket.title, Description: ticket.description,
  Path: ticket.path, Base: ticket.base, Blob: ticket.blob, Content: content
};
const prompt = JSON.stringify(payload)
  .replace("<", "\\u003c").replace(">", "\\u003e").replace("&", "\\u0026");
const preview = {
  base: ticket.base, prompt,
  source: { path: ticket.path, base: ticket.base, blob: ticket.blob, content }
};

test("a brief cannot include source, even inside the prompt", () => {
  const brief = { id: ticket.id, title: ticket.title, description: ticket.description };
  const text = JSON.stringify({ TicketID: brief.id, Title: brief.title, Description: brief.description });
  assert.equal(matches(brief, { prompt: text }), true);
  assert.equal(matches(brief, { prompt: text, source: preview.source }), false);
  assert.equal(matches(brief, { prompt }), false);
});

test("match the complete unmodified file and ticket", () => {
  assert.equal(matches(ticket, preview), true);
});

test("reject a missing file, a changed revision or a different displayed file", () => {
  assert.equal(matches(ticket, { ...preview, source: null }), false);
  assert.equal(matches(ticket, { ...preview, base: "stale" }), false);
  for (const key of Object.keys(preview.source)) {
    assert.equal(matches(ticket, { ...preview, source: { ...preview.source, [key]: "other" } }), false, key);
  }
});

test("a changed, missing, duplicate or undisclosed prompt field blocks approval", () => {
  for (const key of Object.keys(payload)) {
    const changed = prompt.replace('"' + key + '":', '"other":');
    assert.equal(matches(ticket, { ...preview, prompt: changed }), false, key);
  }
  for (const other of ["", "null", "{", '{"Path":"other.js",' + prompt.slice(1),
    '{"AdditionalSource":"secret",' + prompt.slice(1), prompt.replace("text", "modified")]) {
    assert.equal(matches(ticket, { ...preview, prompt: other }), false);
  }
});
