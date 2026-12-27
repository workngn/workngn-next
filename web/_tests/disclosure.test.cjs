const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const source = fs.readFileSync(path.join(__dirname, "..", "disclosure.js"), "utf8");
const matches = vm.runInNewContext(source + "\nmatchingRequest", { TextEncoder });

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

test("revisions disclose only the previous proposal and exact feedback", () => {
  const revised = { ...ticket, id: "WNG-2", revisionOf: ticket.id, previousCommit: "c".repeat(40),
    previousBlob: "d".repeat(40), feedback: "Keep the focus outline." };
  const source = { path: ticket.path, base: revised.previousCommit, blob: revised.previousBlob, content: "revised file" };
  const request = { ...payload, TicketID: revised.id, Base: source.base, Blob: source.blob, Content: source.content,
    RevisionOf: revised.revisionOf, Feedback: revised.feedback };
  const view = { base: ticket.base, prompt: JSON.stringify(request), source };
  assert.equal(matches(revised, view), true);
  for (const key of ["revisionOf", "previousCommit", "previousBlob", "feedback", "base"]) {
    assert.equal(matches({ ...revised, [key]: "changed" }, view), false, key);
  }
  assert.equal(matches(revised, { ...view, source: preview.source }), false);
});

function coordinated(revision = false, count = 2) {
  const base = "a".repeat(40);
  const edited = { id: "WNG-2", title: "Align views", description: "", edit: true, base,
    files: Array.from({ length: count }, (_, i) => ({ path: "web/view" + i + ".css", blob: String(i).repeat(40) })) };
  if (revision) {
    Object.assign(edited, { revisionOf: "WNG-1", previousCommit: "b".repeat(40), feedback: "Restore contrast" });
    for (const f of edited.files) f.previousBlob = "d".repeat(40);
  }
  const sources = edited.files.map((f, i) => ({ path: f.path, base: edited.previousCommit || base,
    blob: f.previousBlob || f.blob, content: "/* file " + i + " */\n" }));
  const body = { TicketID: edited.id, Title: edited.title, Description: edited.description, Base: sources[0].base,
    Files: sources.map(s => ({ Path: s.path, Blob: s.blob, Content: s.content })) };
  if (revision) Object.assign(body, { RevisionOf: edited.revisionOf, Feedback: edited.feedback });
  return { edited, view: { base, sources, prompt: JSON.stringify(body) }, body };
}

test("coordinated previews bind all files in order and keep the original base on revision", () => {
  for (const revision of [false, true]) {
    const { edited, view, body } = coordinated(revision, 4);
    assert.equal(matches(edited, view), true);
    assert.equal(matches(edited, { ...view, source: view.sources[0] }), false);
    assert.equal(matches({ ...edited, path: edited.files[0].path }, view), false);
    assert.equal(matches(edited, { ...view, sources: view.sources.toReversed() }), false);
    assert.equal(matches(edited, { ...view, sources: view.sources.slice(1) }), false);
    assert.equal(matches(edited, { ...view, base: "c".repeat(40) }), false);
    assert.equal(matches(edited, { ...view, prompt: view.prompt.replace('"Files":', '"Files":[],"Files":') }), false);
    for (const k of ["Path", "Blob", "Content", "Undisclosed"]) {
      const changed = structuredClone(body);
      changed.Files[2][k] = "other";
      assert.equal(matches(edited, { ...view, prompt: JSON.stringify(changed) }), false, k);
    }
    for (const k of ["path", "blob", "base", "content"]) {
      const changed = structuredClone(view);
      changed.sources[3][k] = "other";
      assert.equal(matches(edited, changed), false, k);
    }
    if (revision) {
      assert.equal(matches({ ...edited, feedback: "other" }, view), false);
      assert.equal(matches({ ...edited, previousCommit: edited.base }, view), false);
      edited.files[0].previousBlob = "";
      assert.equal(matches(edited, view), false);
    }
  }
});

test("reject ambiguous selections, duplicate paths and oversized combined source", () => {
  for (const count of [1, 5]) {
    const { edited, view } = coordinated(false, count);
    assert.equal(matches(edited, view), false);
  }
  const { edited, view, body } = coordinated();
  assert.equal(matches(ticket, { ...preview, sources: view.sources }), false);
  body.Files[1].Content = view.sources[1].content = "é".repeat(16384);
  assert.equal(matches(edited, { ...view, prompt: JSON.stringify(body) }), false);
  body.Files[1].Content = view.sources[1].content = "small";
  body.Files[1].Path = view.sources[1].path = edited.files[1].path = edited.files[0].path.replace("web/", "WEB/");
  assert.equal(matches(edited, { ...view, prompt: JSON.stringify(body) }), false);
});

test("only selected files can appear in the review, including an unchanged file", () => {
  const changed = vm.runInNewContext(source + "\nchangedFiles");
  const paths = ["web/layout.css", "web/list.css"];
  const patch = "diff --git a/web/list.css b/web/list.css\n+diff --git a/web/layout.css b/web/layout.css\n";
  assert.deepEqual([...changed(paths, patch)], ["web/list.css"]);
  for (const invalid of ["", patch + patch, patch.replaceAll("list.css", "other.css"), patch.replace("b/web/list", "b/web/layout")]) {
    assert.equal(changed(paths, invalid), null);
  }
});
