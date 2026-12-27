const { test } = require("node:test");
const assert = require("node:assert/strict");
const { tickets } = require("../workspace/screens.js");
const { matches } = require("../workspace/triage.js");

const project = { id: "P-1", name: "Garden" };
const item = {
  id: "WNG-1", projectID: project.id, title: "Order roses", description: "Ask the café",
  assigneeID: "A-1", priority: "high", status: "review",
};
const state = {
  user: { id: "me", name: "You" }, agents: [{ id: "A-1", name: "Mira" }],
  items: [
    item,
    { ...item, id: "WNG-2", assigneeID: "" },
    { ...item, id: "WNG-3", assigneeID: "me", status: "done" },
    { ...item, id: "WNG-4", priority: "normal" },
    { ...item, id: "WNG-5", projectID: "P-2" },
  ],
  channels: [{ id: "C-1", projectID: project.id }],
};

test("search spans ticket ID, title and description and combines every filter", () => {
  const filters = { query: "  ROSES   cafe\u0301 wng-1 ", assignee: "A-1", status: "review", priority: "high" };
  assert.equal(matches(item, filters), true);
  for (const [name, value] of Object.entries({ query: "not present", assignee: "me", status: "done", priority: "low" })) {
    assert.equal(matches(item, { ...filters, [name]: value }), false);
  }
  assert.equal(matches(item, { query: "  " }), true);
  assert.equal(matches(item, { query: ".*" }), false);
});

test("board and list count matching tickets only in this project", () => {
  for (const board of [true, false]) {
    const filtered = String(tickets(state, project, board, { assignee: "unassigned" }));
    assert.match(filtered, /1 of 4 tickets/);
    assert.match(filtered, /href="#item\/WNG-2"/);
    assert.doesNotMatch(filtered, /href="#item\/WNG-[1345]"/);
    const all = String(tickets(state, project, board));
    assert.match(all, /4 of 4 tickets/);
    assert.doesNotMatch(all, /WNG-5/);
    const none = String(tickets(state, project, board, { query: '"><script>alert(1)<\/script>' }));
    assert.match(none, /No matching tickets/);
    assert.match(none, /0 of 4 tickets/);
    assert.doesNotMatch(none, /<script>|No tickets yet/);
    assert.doesNotMatch(String(tickets({ ...state, items: [] }, project, board)), /No matching tickets/);
  }
  const board = String(tickets(state, project, true, { priority: "high", status: "review" }));
  assert.match(board, /Review<\/span><span class="count">2/);
  assert.match(board, /Done<\/span><span class="count">0/);
});

test("personal saved views are scoped to this project and never prefill a new tab", () => {
  const saved = { projectID: project.id, name: "Reading", layout: "board", filters: { query: "Private draft" } };
  const snapshot = { ...state, ticketViews: [saved, { ...saved, projectID: "P-2" }] };
  for (const board of [false, true]) {
    const initial = String(tickets(snapshot, project, board));
    assert.match(initial, /Saved views \(1\)/);
    assert.match(initial, /4 of 4 tickets/);
    assert.doesNotMatch(initial, /Private draft|Reading/);
    assert.doesNotMatch(String(tickets({ ...snapshot, reviewAvailable: true }, project, board)), /data-views/);
    const empty = String(tickets(snapshot, { id: "P-3" }, board));
    assert.match(empty, /data-views="create"/);
    assert.doesNotMatch(empty, /data-views="open"|ticket-search/);
    const waiting = String(tickets(snapshot, project, board, { readiness: "waiting" }));
    assert.match(waiting, /value="waiting" selected/);
    assert.match(waiting, /0 of 4 tickets/);
  }
});

test("subtask filters combine with search, assignment, priority and status across plans", () => {
  const planned = {
    ...state,
    items: [...state.items, { ...item, id:"WNG-6" }, { ...item, id:"WNG-7" }],
    plans: [
      {parentID:"WNG-1", tasks:[{itemID:"WNG-2", dependsOn:[]}, {itemID:"WNG-3", dependsOn:[]},
        {itemID:"WNG-6", dependsOn:["WNG-2","WNG-3"]}]},
      {parentID:"WNG-4", tasks:[{itemID:"WNG-7", dependsOn:[]}]},
    ],
  };
  const all = { query:"roses", assignee:"A-1", priority:"high", status:"review" };
  for (const board of [true, false]) {
    const view = filters => String(tickets(planned, project, board, filters));
    assert.doesNotMatch(String(tickets(state, project, board)), /ticket-readiness|class="task-links"/);
    assert.match(view({readiness:"ready"}), /2 of 6 tickets/);
    const waiting = view({...all,readiness:"waiting"});
    assert.match(waiting,/1 of 6 tickets/);
    assert.match(waiting,/class="ticket" href="#item\/WNG-6"/);
    assert.match(waiting,/Waiting on/);
    assert.match(waiting,/href="#item\/WNG-2"/);
    assert.match(waiting,/href="#item\/WNG-1"/);
    assert.doesNotMatch(waiting,/href="#item\/WNG-[347]"/);
    const ready = view({...all,readiness:"ready"});
    assert.match(ready,/1 of 6 tickets/);
    assert.match(ready,/class="ticket" href="#item\/WNG-7"/);
    assert.match(ready,/href="#item\/WNG-4"/);
    assert.match(view({readiness:"ready",status:"done"}), /0 of 6 tickets/);
  }
});

test("linked goals and dependencies combine with readiness and assignee using the full plan", () => {
  const planned = {
    ...state,
    items: [
      { ...item, title: "Plant <roses>" },
      ...state.items.slice(1),
      { ...item, id: "WNG-6" }, { ...item, id: "WNG-7" },
      { ...item, id: "WNG-8" }, { ...item, id: "WNG-9", projectID: "P-2" },
      { ...item, id: "WNG-10", assigneeID: "me" },
    ],
    plans: [
      { parentID: "WNG-1", tasks: [
        { itemID: "WNG-2", dependsOn: [] }, { itemID: "WNG-3", dependsOn: [] },
        { itemID: "WNG-6", dependsOn: ["WNG-2"] }, { itemID: "WNG-7", dependsOn: ["WNG-6"] },
        { itemID: "WNG-10", dependsOn: ["WNG-3"] },
      ] },
      { parentID: "WNG-4", existing: true, tasks: [{ itemID: "WNG-8", dependsOn: [] }] },
      { parentID: "WNG-5", tasks: [{ itemID: "WNG-9", dependsOn: [] }] },
    ],
  };
  for (const board of [false, true]) {
    const view = filters => String(tickets(planned, project, board, filters));
    const ids = filters => [...view(filters).matchAll(/class="ticket" href="#item\/(WNG-\d+)"/g)].map(m => m[1]).sort();
    const goal = { goal: "WNG-1" };
    assert.match(view(goal), /value="WNG-1" selected>WNG-1 · Plant &lt;roses&gt;/);
    assert.doesNotMatch(view(goal), /WNG-5|WNG-9|<roses>/);
    assert.deepEqual(ids(goal), ["WNG-10", "WNG-2", "WNG-3", "WNG-6", "WNG-7"]);
    assert.deepEqual(ids({ goal: "WNG-4" }), ["WNG-8"]);
    assert.deepEqual(ids({ ...goal, dependency: "blocking", readiness: "waiting", assignee: "A-1" }), ["WNG-6"]);
    assert.deepEqual(ids({ ...goal, dependency: "blocking", readiness: "ready", assignee: "unassigned" }), ["WNG-2"]);
    assert.deepEqual(ids({ ...goal, dependency: "dependent", readiness: "ready", assignee: "me" }), ["WNG-10"]);
    assert.deepEqual(ids({ ...goal, dependency: "independent" }), ["WNG-2", "WNG-3"]);
    assert.match(view({ ...goal, assignee: "me", readiness: "waiting" }), /Show all subtasks for WNG-1/);
    assert.doesNotMatch(String(tickets({ ...planned, reviewAvailable: true }, project, board)), /ticket-goal|ticket-dependency/);
  }
  // A completed dependent no longer needs the ticket it once waited on.
  planned.items.find(t => t.id === "WNG-7").status = "done";
  assert.match(String(tickets(planned, project, false, { dependency: "blocking" })), /1 of 8 tickets/);
});

test("sprint progress covers the project sprint even when filters hide its tickets", () => {
  const sprint = { projectID: project.id, name: "First <week>", goal: "Plan & plant", state: "active",
    target: "2028-02-29", tickets: ["WNG-1", "WNG-3"] };
  const snapshot = { ...state, sprints: [sprint, { ...sprint, name: "Other sprint", projectID: "P-2", tickets: ["WNG-5"] }] };
  for (const board of [false, true]) {
    const markup = String(tickets(snapshot, project, board, { query: "unmatched" }));
    assert.match(markup, /1 of 2 done/);
    assert.match(markup, /0 of 4 tickets/);
    assert.match(markup, /First &lt;week&gt;/);
    assert.match(markup, /Plan &amp; plant/);
    assert.match(markup, /Target 2028-02-29/);
    assert.doesNotMatch(markup, /Other sprint|WNG-5/);
    assert.doesNotMatch(String(tickets({ ...snapshot, reviewAvailable: true }, project, board)), /data-sprint|First &lt;week&gt;/);
  }
});
