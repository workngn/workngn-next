const test = require("node:test");
const assert = require("node:assert/strict");
const { inboxGroups, inbox } = require("../workspace/inbox.js");

const item = { id: "WNG-1", projectID: "P-1", messageID: "M-2", title: "Copy <script>", status: "review" };
const state = {
  projects: [{ id: "P-1", name: "Pears & plums" }], items: [item],
  messages: [{ id: "M-2", parentID: "M-1", body: "private content" }],
};
const row = (status, extra) => ({ itemID: item.id, status, text: "private content", ...extra });
const view = (data, selected) => String(inbox(inboxGroups(data), selected));

test("show separate decisions on the same ticket and point to the exact panel and original thread", () => {
  assert.match(view(state), /Ticket review/);
  const data = { ...state, handoffs: [row("review"), row("accepted")],
    checklists: [{input: {item}, replyID: "M-3"}, {input: {item}, text: "private content"}],
    taskResults: [row("failed"), row("running")] };
  const html = view(data);
  assert.match(html, /Pears &amp; plums/);
  assert.match(html, /Copy &lt;script&gt;/);
  assert.match(html, /#thread\/M-1\/M-2\/review/);
  for (const panel of ["task", "check", "handoff"]) assert.match(html, new RegExp("#item/WNG-1/" + panel));
  assert.doesNotMatch(html, /private content|Ticket review|<script>/);
  assert.doesNotMatch(view(data, "reply"), /#item\/WNG-1\/(check|task)/);
});

test("stopped revisions preserve earlier reviews and never reopen an accepted or shared decision", () => {
  const groups = status => inboxGroups({ ...state, taskResults: [row(status), row("failed")] });
  assert.equal(groups("review").stopped.length, 1);
  assert.match(view({ ...state, taskResults: [row("review"), row("failed")] }), /Previous result/);
  assert.equal(groups("accepted").stopped.length, 0);
  assert.equal(groups("accepted").reply.length, 1);
  assert.equal(groups("shared").count, 0);
  const unlinked = { ...state, messages: [], handoffs: [row("accepted")] };
  assert.equal(inboxGroups(unlinked).count, 0);
});

test("latest linked Git outcome uses only public status and never offers a stale or shared reply", () => {
  const git = { ticketID: "WNG-3", edit: true, summary: "private summary" };
  const current = extra => ({ ...state, reviews: [row("accepted", { ...git, ...extra })] });
  assert.match(view(current()), /Git review WNG-3/);
  assert.match(view(current()), /#item\/WNG-1\/review/);
  assert.doesNotMatch(view(current()), /private summary|private content/);
  assert.equal(inboxGroups(current({ stale: true })).count, 0);
  assert.equal(inboxGroups(current({ replyID: "M-4" })).count, 0);
  assert.equal(inboxGroups({ ...state, reviews: [row("interrupted", git)] }).stopped.length, 1);
});

test("empty, busy and long cross-project lists distinguish work in progress from decisions", () => {
  assert.match(view({ items: [], projects: [] }), /Inbox clear/);
  const busy = inboxGroups({ ...state, taskResults: [row("running")] });
  assert.equal(busy.count, 0);
  assert.equal(busy.running.length, 1);
  const items = Array.from({ length: 500 }, (_, i) => ({ ...item, id: "WNG-" + (i+1), projectID: i % 2 ? "P-2" : "P-1" }));
  const all = { ...state, projects: [...state.projects, {id: "P-2", name: "Apples"}], items };
  assert.equal(inboxGroups(all).count, 500);
  assert.match(view(all), /#item\/WNG-500/);
  assert.match(view(all), /Apples/);
});

test("Messages stays separate from ticket counts, with bounded links to exact posts and replies", () => {
  const data = { ...state, readThrough: {"C-1":"M-1","C-2":""},
    channels:[{id:"C-1",projectID:"P-1",name:"daily"},{id:"C-2",projectID:"P-1",name:"social"}],
    messages: Array.from({length:504}, (_, i) => ({
      channelID:i===3?"C-2":"C-1",id:"M-"+(i+1),parentID:i===2?"M-1":"",
      body:i===2?"<em>Thread reply</em>":"Article "+(i+1),
    })),
  };
  const groups = inboxGroups(data);
  assert.equal(groups.count,1);
  const tickets = String(inbox(groups, "all", data));
  assert.match(tickets,/Messages <span>503/);
  assert.doesNotMatch(tickets,/Article|Thread reply|data-mark-channel/);
  const messages = String(inbox(groups, "messages", data));
  assert.match(messages,/Pears &amp; plums/);
  assert.match(messages,/&lt;em&gt;Thread reply/);
  assert.doesNotMatch(messages,/inbox-item|<em>|Article 1\b/);
  for (const route of ["channel/C-1/M-2","thread/M-1/M-3","channel/C-2/M-4","channel/C-1/M-504"]) {
    assert(messages.includes("#"+route+"/catchup"));
  }
  assert.equal(messages.match(/\/catchup"/g).length,4);
  assert.equal(messages.match(/data-mark-channel=/g).length,2);
  data.readThrough={"C-1":"M-504","C-2":"M-4"};
  assert.match(String(inbox(groups,"messages",data)),/All caught up/);
  data.reviewAvailable=true;
  assert.doesNotMatch(String(inbox(groups,"messages",data)),/catchup|inbox\/messages/);
});
