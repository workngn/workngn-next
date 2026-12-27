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
