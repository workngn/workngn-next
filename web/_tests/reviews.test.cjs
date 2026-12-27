const { test } = require("node:test");
const assert = require("node:assert/strict");
const { reviewPanel } = require("../workspace/reviews.js");

const item = { id: "WNG-1", title: "<img>", description: "A & B", status: "backlog" };
const review = { itemID: item.id, ticketID: "WNG-2", status: "accepted", threadID: "M-2", summary: "Accepted." };
const panel = row => String(reviewPanel({ reviewAvailable: true, reviews: [row] }, item));

test("only open checkout items can start Git reviews and show the exact source text", () => {
  assert.equal(reviewPanel({}, item), "");
  assert.equal(reviewPanel({ reviewAvailable: true }, { ...item, status: "done" }), "");
  const preview = panel({ ...review, itemID: "WNG-9" });
  assert.match(preview, /&lt;img&gt;\n\nA &amp; B/);
  assert.match(preview, /review-create/);
});

test("only current unshared demo acceptances can preview a reply in the project", () => {
  assert.match(panel(review), /review-share/);
  for (const change of [{ edit: true }, { handoff: true }, { stale: true }, { status: "review" }, { summary: "" }, { replyID: "M-3" }]) {
    const view = panel({ ...review, ...change });
    assert.match(view, /href="\/#WNG-2"/);
    assert.doesNotMatch(view, /review-share|review-create/);
  }
  assert.match(panel({ ...review, replyID: "M-3" }), /href="#thread\/M-2\/M-3\/review"/);
});

test("the Mac switch guide is limited to linked, current, unstarted briefs", () => {
  const guide = changes => String(reviewPanel({ reviewAvailable: true, codex: {desktop:true},
    reviews:[{ itemID:item.id, ticketID:"WNG-2", status:"backlog", ...changes }] }, item));
  assert.match(guide({}), /Switching and sending require separate confirmation/);
  for (const change of [{edit:true}, {handoff:true}, {stale:true}, {status:"running"}, {status:"failed"}]) {
    assert.doesNotMatch(guide(change), /choose files for Codex/);
  }
});

test("Agents links the current checkout edit to the right project without private details", () => {
  const { reviewActivity } = require("../workspace/reviews.js");
  const edit = { ...review, edit: true, ticketID: "WNG-9", summary: "Private summary", patch: "Private diff",
    prompt: "Private prompt", feedback: "Private feedback", path: "private.css", replyID: "M-5" };
  const state = {
    reviewAvailable: true,
    projects: [{ id: "P-1", name: "Books & music" }, { id: "P-2", name: "<Events>" }],
    items: [1, 2, 3].map(n => ({ id: "WNG-" + n, projectID: "P-" + (n === 1 ? 1 : 2), title: "Private title" })),
    reviews: [edit, { ...edit, itemID: "WNG-2", ticketID: "WNG-6", status: "running", replyID: "" },
      { ...review, itemID: "WNG-3", ticketID: "WNG-8", handoff: true }],
  };
  assert.equal(reviewActivity({ ...state, reviewAvailable: false }), "");
  assert.equal(reviewActivity({ ...state, reviews: [review] }), "");
  const html = String(reviewActivity(state));
  assert.match(html, /&lt;Events&gt;[\s\S]+#item\/WNG-2\/review[\s\S]+Running[\s\S]+\/#WNG-6/);
  assert.match(html, /Books &amp; music[\s\S]+#item\/WNG-1\/review[\s\S]+Accepted locally[\s\S]+Shared[\s\S]+\/#WNG-9/);
  assert.doesNotMatch(html, /private|WNG-8|<button|M-5/i);
  for (const [status, label] of [["backlog", "Not started"], ["review", "Needs review"], ["failed", "Stopped or failed"]]) {
    const row = String(reviewActivity({ ...state, reviews: [{ ...edit, status, stale: true, closed: true, replyID: "" }] }));
    assert(row.includes(label) && row.includes("Ticket changed") && row.includes("Ticket closed"));
  }
});

test("Mac checkout readiness keeps private data and approval in Git review", () => {
  const state = {reviewAvailable:true, codex:{desktop:true}, checkout:"enabled",
    agents:[{id:"A-1",provider:"codex",instructions:"Private instructions"}]};
  const assigned = {...item, assigneeID:"A-1"};
  const show = (change, checkout = "enabled") => String(reviewPanel({...state, checkout,
    reviews:[{...review,status:"backlog",patch:"Private patch",...change}]},assigned));
  assert.match(String(reviewPanel(state,assigned)), /Create the Git review/);
  assert.match(show({}, "offline"), /Connect Codex for this checkout/);
  assert.match(show({}, "busy"), /Wait for the active job/);
  assert.match(show({closed:true}), /Reopen/);
  assert.match(show({stale:true}), /Compare/);
  assert.match(show({edit:true,status:"running"}), /Stop run/);
  assert.match(show({edit:true,status:"failed"}), /new preview/);
  assert.match(show({edit:true,status:"review"}), /Inspect/);
  assert.doesNotMatch(show({handoff:true}), /Check checkout/);
  assert.doesNotMatch(show({edit:true}), /Private instructions|Private patch|review-create/);
});
