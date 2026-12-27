const { test } = require("node:test");
const assert = require("node:assert/strict");
const { personalSession } = require("../workspace/task-request.js");

test("polls expose no owner key, use the unlocked view on change and stop on restart", async t => {
  const original = { location: global.location, sessionStorage: global.sessionStorage, fetch: global.fetch };
  t.after(() => Object.assign(global, original));
  global.location = { hash: "" };
  global.sessionStorage = { getItem: () => JSON.stringify({ workspaceID: "first", key: "invented" }) };
  let workspaceID = "first";
  const requests = [];
  global.fetch = async (path, { headers }) => {
    const owner = headers["X-Workngn-Owner"];
    requests.push([path, !!owner]);
    const data = path.endsWith("?changes") ? { revision: 3 } : { codex: { enabled: true, unlocked: !!owner } };
    return Response.json({ workspaceID, ...data });
  };
  const { exchange, changes } = personalSession();
  await exchange("/api/workspace");
  requests.length = 0;
  assert.equal(await changes(3), undefined);
  const { next, revision } = await changes(2);
  assert.equal(next.codex.unlocked, true);
  assert.equal(revision, 3);
  assert.deepEqual(requests, [
    ["/api/workspace?changes", false], ["/api/workspace?changes", false], ["/api/workspace", true],
  ]);
  workspaceID = "restarted";
  await assert.rejects(changes(3), /reload/);
  await assert.rejects(exchange("/api/workspace/items", { title: "Draft" }), /reload/);
  assert.equal(requests.length, 4);
  assert.deepEqual(requests.at(-1), ["/api/workspace?changes", false]);
});
