// Run through personal-journey.cjs --activity with the isolated desktop helper.
const { expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

module.exports = async function activity({ page, engine, origin, mode, called, approvals, connected, recovering, capture, nav }) {
  const panel = page.locator(".task-activity");
  const row = n => panel.locator('[data-item="WNG-' + n + '"]');
  const agents = () => nav('[href="#agents"]');
  const dialog = page.locator("dialog[open]");
  const submit = () => dialog.locator("[type=submit]").press("Enter");
  const run = () => dialog.getByRole("button", { name: "Approve and run Codex" }).press("Enter");
  const selected = n => dialog.locator('[name=message][value="M-' + n + '"]');
  const bodies = ["Library at noon", "Garden at three"];
  if (!connected) {
    await agents();
    await expect(panel).toHaveCount(0);
    await expect(page.locator("[data-supervise]")).toHaveCount(0);
    assert(!fs.existsSync(called));
    return;
  }
  if (!recovering) {
    const { workspaceID } = await fetch(origin + "api/workspace").then(r => r.json());
    async function seed(route, data) {
      const res = await fetch(origin + "api/workspace/" + route, { method: "POST",
        headers: { "Content-Type": "application/json", "X-Workspace-ID": workspaceID }, body: JSON.stringify(data) });
      assert(res.ok, route);
    }
    await seed("agents", { name: "Robin", role: "Editor", provider: "codex" });
    for (const [index, name] of ["Reading circle", "Music club"].entries()) {
      const n = index + 1;
      await seed("projects", { name });
      await seed("messages", { channelID: "C-" + n, body: bodies[index] });
      await seed("items", { projectID: "P-" + n, messageID: "M-" + n, title: "Draft an invitation", assigneeID: "A-1" });
    }
  }
  const n = recovering ? 2 : 1;
  mode("hang");
  await page.goto(origin + "#item/WNG-" + n + "/task");
  await page.reload();
  await page.locator("[data-task=select]").press("Enter");
  await selected(n).check();
  await submit();
  await expect(dialog).toContainText("Charges may apply");
  await run();
  await expect.poll(() => fs.existsSync(called)).toBe(true);
  await expect(page.locator("[data-task=cancel]")).toBeVisible();
  await agents();
  await expect(row(n)).toContainText("Running");
  await expect(panel.locator("[data-supervise=cancel]")).toHaveCount(1);
  if (!recovering) {
    capture();
    await row(1).getByRole("button", { name: "Stop run on WNG-1" }).press("Enter");
    await expect(row(1)).toContainText("Stopped");
    fs.unlinkSync(called);
    return;
  }

  await expect(panel.locator(".run-row").first()).toContainText("Music club · WNG-2");
  await expect(row(1)).toContainText("Reading circle · WNG-1");
  await expect(row(1)).toContainText("Interrupted");
  for (const body of bodies) await expect(panel).not.toContainText(body);
  assert(await page.locator("#agents-panel").evaluate(el => el.scrollWidth <= el.clientWidth));
  if (process.env.WORKNGN_ACTIVITY_SHOTS) {
    await page.screenshot({ path: path.join(process.env.WORKNGN_ACTIVITY_SHOTS, engine.name() + ".png") });
  }
  const recover = row(1).getByRole("button", { name: "Recover choices for WNG-1" });
  const stop = row(2).getByRole("button", { name: "Stop run on WNG-2" });
  // An outdated control for the same ticket must not target a replacement run.
  for (const control of [stop, recover]) {
    await control.evaluate(button => { button.dataset.result = "obsolete"; });
    await control.press("Enter");
    await expect(page.locator("#error")).toContainText("The run changed");
    await expect(dialog).toHaveCount(0);
    await agents();
    await expect(row(2)).toContainText("Running");
  }
  await recover.press("Enter");
  await expect(page).toHaveURL(origin + "#item/WNG-1/task");
  await expect(selected(1)).toBeChecked();
  await expect(dialog).not.toContainText(bodies[1]);
  await expect(dialog.locator("[type=submit]")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await agents();
  await row(2).locator("a").press("Enter");
  await expect(page).toHaveURL(origin + "#item/WNG-2/task");
  await expect(page.locator("#task-title")).toBeFocused();
  await agents();
  await stop.press("Enter");
  await expect(row(2)).toContainText("Stopped");
  await expect(row(1)).toContainText("Interrupted");
  await expect(panel.locator("[data-supervise=cancel]")).toHaveCount(0);
  assert.equal(approvals.size, 2);
  fs.unlinkSync(called);

  mode("task");
  await recover.press("Enter");
  await expect(selected(1)).toBeChecked();
  await submit();
  for (const text of ["WNG-1", bodies[0], "1 of 2 remaining", "Charges may apply"]) await expect(dialog).toContainText(text);
  await expect(dialog).not.toContainText(bodies[1]);
  assert.equal(approvals.size, 2);
  assert(!fs.existsSync(called));
  await run();
  await expect(page.locator("[data-task=accept]")).toBeVisible();
  assert.equal(approvals.size, 3);
  fs.unlinkSync(called);
  await agents();
  await expect(row(1)).toContainText("Ready to review");
  await expect(row(2)).toContainText("Stopped");
  await expect(panel).not.toContainText("our meeting starts");
  await expect(panel.locator("[data-supervise]")).toHaveCount(0);
};
