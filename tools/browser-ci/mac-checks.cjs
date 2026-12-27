// One runner, at most two child suites. Keep Git-heavy jobs together so
// they don't compete with each other. Each script creates its own fixtures.
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const { isAbsolute } = require("node:path");

function suites(helper) {
  if (!helper || !isAbsolute(helper)) throw new Error("Expected an absolute path to the built workngn helper");
  return [
    [
      ["tools/workspace-windows.cjs"],
      ["tools/workspace-plans.cjs"],
      ["tools/review-inbox.cjs"],
      ["tools/team-entry.cjs"],
      ["tools/personal-onboarding.cjs", helper],
      ["tools/personal-navigation.cjs", helper],
      ["tools/agent-library.cjs", helper],
      ["tools/offline-planner.cjs", helper],
      ["tools/workspace-sprints.cjs"],
      ["tools/personal-journey.cjs", helper],
      ["tools/personal-journey.cjs", helper, "--supervision"],
      ["tools/personal-journey.cjs", helper, "--history"],
      ["tools/personal-journey.cjs", helper, "--activity"],
      ["tools/personal-journey.cjs", helper, "--goals"],
    ],
    [
      ["tools/linked-reviews.cjs"],
      ["tools/offline-jobs.cjs"],
      ["tools/git-codex.cjs"],
      ["tools/file-handoff.cjs"],
    ],
  ];
}

async function execute(args) {
  const name = [args[0], ...args.slice(2)].join(" ");
  const start = performance.now();
  console.log("Starting", name);
  const child = spawn(process.execPath, args, {stdio: ["ignore", "inherit", "inherit"]});
  const [code, signal] = await once(child, "exit");
  const duration = ((performance.now() - start) / 1000).toFixed(1) + "s";
  if (code !== 0) throw new Error(name + " failed after " + duration + " (" + (signal || code) + ")");
  console.log("Passed", name, duration);
}

async function run(groups, invoke = execute) {
  const failures = [];
  await Promise.all(groups.map(async group => {
    for (const args of group) {
      // Let the other active suite finish its cleanup, even on failure.
      if (failures.length) break;
      try { await invoke(args); }
      catch (error) { failures.push(error); }
    }
  }));
  if (failures.length) throw new AggregateError(failures, "Mac browser checks failed");
}

module.exports = { suites, run };
if (require.main === module) {
  run(suites(process.argv[2])).catch(error => {
    console.error(error);
    process.exitCode = 1;
  });
}
