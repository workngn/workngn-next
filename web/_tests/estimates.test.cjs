const { test } = require("node:test");
const assert = require("node:assert/strict");
const { estimate, totals } = require("../workspace/estimates.js");
const { dialogForm } = require("../workspace/screens.js");

test("story point totals distinguish zero, missing and unselected tickets", () => {
  const items = [undefined, "", "0", "1", "13"].map((storyPoints, id) => ({ id, storyPoints }));
  assert.equal(estimate("0"), "0 points");
  assert.equal(estimate(undefined), "Unestimated");
  assert.equal(totals(items), "14 story points · 2 unestimated");
  assert.equal(totals(items, new Set([0, 2, 3])), "1 story point · 1 unestimated");
  assert.equal(totals(items, new Set()), "0 story points · 0 unestimated");
});

test("only personal ticket editors offer estimates", () => {
  const state = { items: [{id:"WNG-1",storyPoints:"0"}], agents:[], messages:[], user:{id:"me", name:"You"} };
  for (const kind of ["ticket", "edit"]) {
    const render = reviewAvailable => String(dialogForm(kind, {...state, reviewAvailable}, {id:"P-1"}, "WNG-1"));
    assert.match(render(false), /name="storyPoints"/);
    if (kind === "edit") assert.match(render(false), /name="storyPoints"[^>]+value="0"/);
    assert.doesNotMatch(render(true), /storyPoints/);
  }
});
