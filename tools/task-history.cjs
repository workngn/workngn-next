// Run through personal-journey.cjs --history with the simulated CLI.
const { expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

module.exports = async function history({ page, engine, origin, mode, called, approvals, connected, recovering, capture }) {
  const panel = page.locator(".task");
  const action = name => panel.locator('[data-task="' + name + '"]');
  const dialog = page.locator("dialog[open]");
  const submit = () => dialog.locator("[type=submit]").press("Enter");
  const check = id => dialog.locator('input[value="M-' + id + '"]');
  const feedback = dialog.locator("[name=feedback]");
  const row = n => dialog.locator("li").filter({ hasText: new RegExp("Run " + n + " ·") });
  const snapshot = () => fetch(origin + "api/workspace").then(r => r.json());
  const first = "Reminder: our meeting starts at noon.";
  const revised = "Book club meets at noon in the library.";
  const note = "Include the room <by name>.";
  const other = "Separate conversation";
  const assertIdle = count => {
    assert.equal(approvals.size, count);
    assert(!fs.existsSync(called));
  };
  const shot = async name => {
    for (const selector of ["#view", "dialog[open]"]) {
      assert(await page.locator(selector).evaluate(el => el.scrollWidth <= el.clientWidth));
    }
    if (process.env.WORKNGN_HISTORY_SHOTS) {
      await page.screenshot({ path: path.join(process.env.WORKNGN_HISTORY_SHOTS, name + "-" + engine.name() + ".png") });
    }
  };
  async function run(number, scenario, edit, message) {
    mode(scenario);
    if (number !== 4) {
      await action("select").press("Enter");
      if (edit) await feedback.fill(edit);
      if (message) await check(message).check();
    }
    await submit();
    await expect(dialog).toContainText("Charges may apply");
    await expect(dialog).toContainText("test-model");
    await expect(dialog).not.toContainText(other);
    if (number === 4) {
      for (const text of [first, note, "Updated invitation", "Library at noon", "3 of 3 remaining"]) {
        await expect(dialog).toContainText(text);
      }
      await expect(dialog).not.toContainText("Use a shorter title");
      await expect(dialog).not.toContainText("Second message");
    }
    assertIdle(number - 1);
    await dialog.getByRole("button", { name: "Approve and run Codex" }).press("Enter");
    await expect.poll(() => fs.existsSync(called)).toBe(true);
    if (scenario === "hang") {
      await expect(action("cancel")).toBeVisible();
      if (number === 3) capture();
      await action("cancel").press("Enter");
    }
    await expect(action("history")).toHaveText("Run history (" + number + ")");
    await expect(action("accept")).toBeVisible();
    if (scenario === "private") await expect(panel).toContainText("No confirmed result");
    if (scenario === "hang") await expect(panel).toContainText("Stopped.");
    await expect(panel.locator(".check-text")).toHaveText(number < 4 ? first : revised);
    assert.equal(approvals.size, number);
    fs.unlinkSync(called);
  }

  if (connected && !recovering) {
    const { workspaceID } = await snapshot();
    async function seed(route, data) {
      const response = await fetch(origin + "api/workspace/" + route, {
        method: "POST", headers: { "Content-Type": "application/json", "X-Workspace-ID": workspaceID },
        body: JSON.stringify(data),
      });
      assert(response.ok, route);
    }
    await seed("projects", { name: "Reading circle" });
    await seed("messages", { channelID: "C-1", body: "Library at noon" });
    await seed("messages", { channelID: "C-1", parentID: "M-1", body: "Second message" });
    await seed("messages", { channelID: "C-1", body: other });
    await seed("agents", { name: "Robin", role: "Editor", provider: "codex", instructions: "Keep it short." });
    await seed("items", { projectID: "P-1", messageID: "M-2", assigneeID: "A-1", title: "Draft an invitation" });
  }
  await page.goto(origin + "#item/WNG-1/task");
  await page.reload();
  await expect(page.locator("#task-title")).toBeFocused();
  if (!connected) {
    await expect(panel).toContainText("Shared in thread");
    await expect(action("history")).toHaveCount(0);
    await expect(panel).not.toContainText(first);
    await expect(panel).not.toContainText(note);
    assertIdle(6);
    return;
  }
  if (!recovering) {
    await run(1, "task");
    await run(2, "private", note, 1);
    await run(3, "hang", "Use a shorter title", 2);
    return;
  }

  await expect(panel).toContainText("Interrupted.");
  await expect(panel).toContainText("Run 1 · Robin · Ready to review");
  await page.locator("[data-action=edit]").press("Enter");
  await dialog.locator("[name=title]").fill("Updated invitation");
  await submit();
  await expect(dialog).toHaveCount(0);
  await action("history").press("Enter");
  await expect(dialog.locator("h2")).toBeFocused();
  await expect(dialog.locator("li")).toHaveCount(3);
  await expect(dialog).not.toContainText(other);
  await expect(dialog).not.toContainText("private data");
  await row(3).locator("summary").press("Enter");
  await expect(row(3)).toContainText("Interrupted.");
  await expect(row(3)).toContainText("Use a shorter title");
  await row(3).locator("summary").press("Enter");
  await row(2).locator("summary").press("Enter");
  await expect(row(2)).toContainText(note);
  await expect(row(2)).toContainText("Library at noon");
  await expect(row(2)).not.toContainText("Second message");
  await shot("recover");
  await row(2).locator("[data-restore]").press("Enter");
  await expect(dialog).toContainText("choices from run 2");
  await expect(feedback).toHaveValue(note);
  await expect(check(1)).toBeChecked();
  await expect(check(2)).not.toBeChecked();
  assertIdle(3);
  await run(4, "taskrevision");
  await action("history").press("Enter");
  await expect(dialog.locator("[data-restore]")).toHaveCount(0);
  await expect(row(1)).toContainText("Earlier draft");
  await page.keyboard.press("Escape");
  await expect(action("history")).toBeFocused();
  await expect(page.locator(".task-history")).toHaveCount(0);

  await run(5, "private", "Mention parking");
  await run(6, "hang", "Check the time");
  await expect(panel).toContainText("0 of 3 remaining");
  await expect(action("recover")).toHaveCount(0);
  await action("history").press("Enter");
  await expect(dialog.locator("[data-restore]")).toHaveCount(0);
  await expect(dialog.locator("li")).toHaveCount(5);
  await dialog.getByText("Older runs").press("Enter");
  await expect(dialog.locator("h2")).toBeFocused();
  await row(1).locator("summary").press("Enter");
  await expect(row(1)).toContainText(first);
  await dialog.getByText("Newer runs").press("Enter");
  await expect(row(4)).toContainText("Revision of run 1");
  await dialog.getByText("Close").press("Enter");
  await action("accept").press("Enter");
  await expect(panel).not.toContainText("Run stopped");
  assert.equal((await snapshot()).messages.length, 3);
  await action("share").press("Enter");
  await expect(panel).toContainText("Shared in thread");
  await action("history").press("Enter");
  await row(4).locator("summary").press("Enter");
  await expect(row(4)).toContainText("Accepted locally");
  await expect(row(4)).toContainText(revised);
  await shot("shared");
  await page.keyboard.press("Escape");
  await panel.getByText("View in thread").press("Enter");
  await expect(page.locator("#message-M-4")).toBeFocused();
  await expect(page.locator("#message-M-4")).toContainText(revised);
  await expect(page.locator(".history")).not.toContainText(note);
  const publicState = await snapshot();
  assert.equal(publicState.messages.length, 4);
  assert(publicState.taskResults.every(r => !r.feedback && !r.text && !r.log && !r.messageIDs));
  assertIdle(6);
};
