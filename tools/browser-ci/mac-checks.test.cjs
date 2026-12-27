const { test } = require("node:test");
const assert = require("node:assert/strict");
const { spawnSync } = require("node:child_process");
const { mkdirSync, mkdtempSync, rmSync, writeFileSync } = require("node:fs");
const { tmpdir } = require("node:os");
const { join } = require("node:path");
const { suites, run } = require("./mac-checks.cjs");

test("all eleven Mac journeys run once with at most two simultaneous fixtures", async () => {
  const helper = "/scratch/workngn";
  const seen = [];
  let active = 0, peak = 0;
  await run(suites(helper), async args => {
    seen.push(args.join(" "));
    peak = Math.max(peak, ++active);
    await new Promise(resolve => setImmediate(resolve));
    active--;
  });
  assert.equal(peak, 2);
  const paths = ["workspace-windows", "workspace-plans", "review-inbox", "linked-reviews",
    "file-handoff", "git-codex", "offline-jobs", "team-entry"].map(name => "tools/" + name + ".cjs");
  for (const flag of ["", " --supervision", " --goals"]) paths.push("tools/personal-journey.cjs " + helper + flag);
  assert.deepEqual(seen.sort(), paths.sort());
});

test("either failure stops new work and waits for the other fixture to finish", async () => {
  for (const failed of [0, 1]) {
    let cleaned = false;
    const seen = [];
    await assert.rejects(run([[0, 2], [1, 3]], async value => {
      seen.push(value);
      if (value === failed) throw new Error("failed");
      await new Promise(resolve => setImmediate(resolve));
      cleaned = true;
    }), error => error instanceof AggregateError && error.errors[0].message === "failed");
    assert.deepEqual(seen, [0, 1]);
    assert(cleaned);
  }
});

test("a failing child in either lane makes the CI command exit nonzero", t => {
  const dir = mkdtempSync(join(tmpdir(), "mac-checks-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  mkdirSync(join(dir, "tools"));
  const helper = join(dir, "workngn");
  const groups = suites(helper);
  for (const failed of [0, 1]) {
    // Later scripts succeed so a missing failure status cannot hide behind ENOENT.
    groups.forEach((jobs, index) => jobs.forEach(([script], step) => {
      const code = index === failed && step === 0 ? 17 : 0;
      writeFileSync(join(dir, script), "process.exit(" + code + ")");
    }));
    const result = spawnSync(process.execPath, [require.resolve("./mac-checks.cjs"), helper],
      { cwd: dir, encoding: "utf8", timeout: 10000 });
    assert.equal(result.status, 1);
    assert(result.stderr.includes(groups[failed][0][0] + " failed"));
    assert(result.stderr.includes("(17)"));
  }
});
