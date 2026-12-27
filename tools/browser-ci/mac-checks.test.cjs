const { test } = require("node:test");
const assert = require("node:assert/strict");
const { spawnSync } = require("node:child_process");
const { mkdirSync, mkdtempSync, rmSync, writeFileSync } = require("node:fs");
const { tmpdir } = require("node:os");
const { join } = require("node:path");
const { suites, run } = require("./mac-checks.cjs");

test("all eighteen Mac journeys run once with at most two simultaneous fixtures", async () => {
  const helper = "/scratch/Workngn Next/workngn";
  const groups = suites(helper);
  assert.equal(groups.length, 2);
  const seen = [];
  let active = 0, peak = 0;
  await run(groups, async args => {
    seen.push(args);
    peak = Math.max(peak, ++active);
    await new Promise(resolve => setImmediate(resolve));
    active--;
  });
  assert.equal(peak, 2);
  const commands = ["workspace-windows", "workspace-plans", "review-inbox", "linked-reviews",
    "file-handoff", "git-codex", "offline-jobs", "team-entry"].map(name => ["tools/" + name + ".cjs"]);
  commands.push(["tools/workspace-sprints.cjs"]);
  for (const name of ["personal-onboarding", "personal-navigation", "agent-library", "offline-planner"]) {
    commands.push(["tools/" + name + ".cjs", helper]);
  }
  for (const flags of [[], ["--supervision"], ["--goals"], ["--history"], ["--activity"]]) {
    commands.push(["tools/personal-journey.cjs", helper, ...flags]);
  }
  assert.deepEqual(seen.sort(), commands.sort());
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
  const helper = join(dir, "Workngn Next", "workngn");
  const groups = suites(helper);
  for (const [script] of groups.flat()) writeFileSync(join(dir, script), "");
  const failures = [
    groups[0][0], groups[1][0],
    ["tools/personal-onboarding.cjs", helper],
    ["tools/personal-navigation.cjs", helper],
    ["tools/agent-library.cjs", helper],
    ["tools/offline-planner.cjs", helper],
    ["tools/workspace-sprints.cjs"],
    ["tools/personal-journey.cjs", helper, "--history"],
    ["tools/personal-journey.cjs", helper, "--activity"],
  ];
  for (const [script, ...args] of failures) {
    // A script can run in several modes. Fail only the exact invocation under test.
    const file = join(dir, script);
    writeFileSync(file, `
      const { isDeepStrictEqual } = require("node:util");
      if (isDeepStrictEqual(process.argv.slice(2), ${JSON.stringify(args)})) process.exit(17);
    `);
    const result = spawnSync(process.execPath, [require.resolve("./mac-checks.cjs"), helper],
      { cwd: dir, encoding: "utf8", timeout: 10000 });
    writeFileSync(file, "");
    assert.equal(result.status, 1, result.stderr);
    assert(result.stderr.includes([script, ...args.slice(1)].join(" ") + " failed"));
    assert(result.stderr.includes("(17)"));
  }
});
