const { test } = require("node:test");
const assert = require("node:assert/strict");
const { conversation, sidebar, tickets, welcome } = require("../workspace/screens.js");

const project = { id: "P-2", name: "Book club" };
const channel = { id: "C-2", projectID: project.id, name: "general" };
const state = {
  projects: [project], channels: [{ id: "C-1", projectID: "P-1", name: "other" }, channel],
  user: { id: "me", name: "You" }, messages: [], items: [], agents: [],
};

test("a fresh personal workspace has one project action with a labeled field and local storage guidance", () => {
  const fresh = { ...state, projects: [], channels: [] };
  const start = String(welcome(fresh));
  assert.match(start, /<h2[^>]*>Create your first project<\/h2>/);
  assert.match(start, /<form[^>]*data-kind="project"/);
  assert.match(start, /<label[^>]*>Project name/);
  assert.match(start, /<input[^>]*name="name"[^>]*required[^>]*maxlength="80"/);
  assert.match(start, /aria-describedby="project-guide project-storage"/);
  assert.match(start, /id="project-guide"[^>]*>.*#general/);
  assert.match(start, /id="project-storage"[\s\S]*offline without an account[\s\S]*unencrypted/);
  assert.equal(start.match(/type="submit"/g).length, 1);
  const nav = String(sidebar(fresh, null, null, "start"));
  assert.match(nav, /href="#start" aria-current=page/);
  assert.doesNotMatch(nav, /data-action="project"/);
  assert.match(String(sidebar(state, project, channel, "channel")), /data-action="project"/);
});

test("only an empty personal channel explains the first post and keeps the current draft", () => {
  const empty = String(conversation(state, { ...channel, name: "a < b" }, null, "Draft & notes"));
  assert.match(empty, /Start a conversation/);
  assert.match(empty, /#a &lt; b/);
  assert.match(empty, /Create ticket/);
  assert.match(empty, />Draft &amp; notes<\/textarea>/);
  assert.doesNotMatch(empty, /class="message"|data-action="ticket"/);
  const message = { id: "M-1", channelID: channel.id, body: "Notes", createdAt: "2026-01-01T00:00:00Z" };
  const posted = { ...state, messages: [message] };
  for (const root of [null, message]) {
    assert.doesNotMatch(String(conversation(posted, channel, root)), /Start a conversation/);
  }
});

test("the empty ticket list points to a channel in this project and leaves the board alone", () => {
  const list = String(tickets(state, project, false));
  assert.match(list, /No tickets yet/);
  assert.match(list, /href="#channel\/C-2"[^>]*>Open #general/);
  assert.doesNotMatch(list, /#channel\/C-1/);
  assert.doesNotMatch(String(tickets(state, project, true)), /Open #general|No tickets yet/);
  const missing = String(tickets({ ...state, channels: [] }, project, false));
  assert.doesNotMatch(missing, /#channel\//);
});

test("checkout workspaces retain their existing introduction and navigation", () => {
  const checkout = { ...state, reviewAvailable: true };
  assert.match(String(welcome(checkout)), /Welcome to Workngn/);
  assert.doesNotMatch(String(welcome(checkout)), /Create your first project/);
  assert.match(String(sidebar({ ...checkout, projects: [], channels: [] }, null, null, "start")), /Code review[\s\S]*data-action="project"/);
  assert.match(String(conversation(checkout, channel)), /Post an idea or a task/);
  assert.match(String(tickets(checkout, project, false)), /Open conversation/);
});

test("the offline planner prioritizes marked tasks, removes repeated lines and keeps questions separate", () => {
  const { planNotes } = require("../workspace/offline-planner.js");
  assert.deepEqual(planNotes("Invite Sam\n- ! Reserve room\nInvite Sam\nWhen?\nمتى؟\nWhere？"), [
    ["Next step", ["Reserve room"]], ["Then", ["Invite Sam"]], ["Open questions", ["When?", "متى؟", "Where？"]],
  ]);
  assert.deepEqual(planNotes("Where?"), [["Open questions", ["Where?"]]]);
  assert.deepEqual(planNotes("   \n- "), []);
});

test("the personal planner starts in the current project and saved work stays reachable", () => {
  const empty = String(conversation(state, channel));
  assert.match(empty, /data-planner="P-2"/);
  assert.match(String(tickets(state, project, false)), /data-planner="P-2"/);
  const saved = { ...state, items: [{ id: "WNG-1", projectID: "P-1" }, { id: "WNG-2", projectID: "P-2", title: "<Notes>" }] };
  const next = String(conversation(saved, channel));
  assert.match(next, /href="#item\/WNG-2"/);
  assert.match(next, /&lt;Notes&gt;/);
  assert.doesNotMatch(next, /data-planner|WNG-1/);
  assert.doesNotMatch(String(conversation({ ...state, reviewAvailable: true }, channel)), /data-planner/);
});
