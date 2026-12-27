const { test } = require("node:test");
const assert = require("node:assert/strict");
const { results } = require("../workspace/message-search.js");
const { conversation } = require("../workspace/screens.js");

const p = { id: "P-1", name: "Almanac" };
const general = { id: "C-1", projectID: p.id, name: "general" };
const root = { id: "M-1", channelID: "C-1", body: "Meet at the café", createdAt: "2026-01-01T00:00:00Z" };
const reply = { ...root, id: "M-2", parentID: root.id, body: "CAFE\u0301 open? <img src=x>" };
const state = {
  channels: [general, { ...general, id: "C-2", name: "plans" }, { ...general, id: "C-3", projectID: "P-2" }],
  messages: [root, reply, { ...root, id: "M-3", channelID: "C-2" },
    { ...root, id: "M-4", channelID: "C-3", body: "Café in another project" }],
  user: { name: "You" }, items: [{ title: "Private ticket" }],
  agents: [{ instructions: "Private profile" }], taskResults: [{ text: "Private draft" }],
  checklists: [{ text: "Private checklist" }],
};

test("show only matching posts and replies in project channels, with exact destinations", () => {
  const all = String(results(state, p, { query: " CAFÉ " }));
  assert.match(all, /3 results/);
  assert.match(all, /#channel\/C-1\/M-1/);
  assert.match(all, /#thread\/M-1\/M-2/);
  assert.ok(all.indexOf("M-3") < all.indexOf("M-2"));
  assert.doesNotMatch(all, /M-4|another project|<img/);
  assert.match(all, /<mark>CAFÉ<\/mark>/);
  const scoped = String(results(state, p, { query: "café", channel: "C-2" }));
  assert.match(scoped, /1 result/);
  assert.doesNotMatch(scoped, /M-1|M-2/);
  assert.doesNotMatch(String(results(state, p, { query: "café", channel: "C-3" })), /another project/);
});

test("search treats punctuation literally and never indexes private workspace fields", () => {
  for (const query of ["Private", ".*", "[", "general"]) {
    const text = String(results(state, p, { query }));
    assert.match(text, /No matching messages/);
    assert.doesNotMatch(text, /href=|draft|checklist|ticket/);
  }
  const html = String(results(state, p, { query: "<img src=x>" }));
  assert.match(html, /<mark>&lt;img src=x&gt;<\/mark>/);
  assert.doesNotMatch(html, /<img/);
});

test("long messages keep the matched text in a bounded snippet", () => {
  const long = { ...root, body: "a".repeat(8000) + "deadline" + "b".repeat(7000) };
  const html = String(results({ ...state, messages: [long] }, p, { query: "deadline" }));
  assert.match(html, /<mark>deadline<\/mark>/);
  assert.ok(html.length < 1300);
});

test("a result targets one reply without replacing the thread draft", () => {
  const html = String(conversation(state, general, root, "pending reply", reply));
  assert.equal(html.match(/aria-current="location"/g).length, 1);
  assert.match(html, /id="message-M-2"/);
  assert.match(html, /href="#search\/P-1"/);
  assert.match(html, /pending reply/);
});
