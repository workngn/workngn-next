const { test } = require("node:test");
const assert = require("node:assert/strict");
const { desktopHandlers, ownerResponse, hasDrafts } = require("../workspace/desktop.js");

function example() {
  const win = {
    location: { protocol: "http:", hostname: "127.0.0.1", port: "3210", pathname: "/" },
    webkit: { messageHandlers: { workngnSetup: { postMessage() {} } } },
  };
  win.top = win;
  return win;
}

test("only the desktop main page with a setup handler offers native setup", () => {
  assert.equal(desktopHandlers(), null);
  const win = example();
  assert.equal(desktopHandlers(win).owner, undefined);
  const handlers = win.webkit.messageHandlers;
  handlers.workngnOwner = { postMessage() {} };
  assert.equal(desktopHandlers(win).owner, handlers.workngnOwner);
  win.location.hostname = "example.invalid";
  assert.equal(desktopHandlers(win), null);
  win.location.hostname = "127.0.0.1";
  win.top = {};
  assert.equal(desktopHandlers(win), null);
  win.top = win;
  delete handlers.workngnSetup;
  assert.equal(desktopHandlers(win), null);
});

test("only the operation, JSON body and workspace ID cross the Mac bridge", async () => {
  const sent = [];
  const owner = { async postMessage(value) {
    sent.push(value);
    return { status: 200, body: '{"workspaceID":"instance"}', createdID: "P-1" };
  } };
  const path = "/api/workspace";
  const first = await ownerResponse(owner, path);
  assert.deepEqual(await first.json(), { workspaceID: "instance" });
  const created = await ownerResponse(owner, path + "/projects", { name: "Test" }, "instance");
  assert.equal(created.headers.get("X-Created-ID"), "P-1");
  assert.deepEqual(sent, [
    { path, body: null, workspaceID: "" },
    { path: path + "/projects", body: '{"name":"Test"}', workspaceID: "instance" },
  ]);
  const error = await ownerResponse({ postMessage: () => ({ status: 409, body: '{"error":"stale"}', createdID: "" }) }, path);
  assert.equal(error.ok, false);
  await assert.rejects(ownerResponse({ postMessage() { throw Error("native detail"); } }, path), /Cannot reach/);
});

test("draft warnings include hidden conversations, open editors and active runs", () => {
  const drafts = new Map([["C-1", ""], ["M-4", "remember"]]);
  assert.equal(hasDrafts({ drafts }), true);
  drafts.delete("M-4");
  assert.equal(hasDrafts({ drafts }), false);
  for (const field of ["busy", "pending", "editing", "assignment"]) {
    assert.equal(hasDrafts({ drafts, [field]: true }), true);
  }
  assert.equal(hasDrafts({ drafts, results: [{ status: "running" }] }), true);
  assert.equal(hasDrafts({ drafts, results: [{ status: "accepted" }] }), false);
});
