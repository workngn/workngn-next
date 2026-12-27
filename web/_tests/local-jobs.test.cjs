const {test} = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const source = fs.readFileSync(path.join(__dirname, "..", "local-jobs.js"), "utf8");
const LocalJobs = vm.runInNewContext(source + "\nLocalJobs");

const first = {id:"WNG-1",provider:"demo",status:"backlog"};
const second = {...first,id:"WNG-2"};
const active = {...first,status:"running",runID:"one"};
test("personal provider work never takes an offline slot or exposes a stop", () => {
  const jobs = new LocalJobs();
  for (const provider of [undefined, "codex"]) {
    const hidden = {...active, provider};
    assert.equal(jobs.canStart(first,[first,hidden]),false);
    assert.equal(jobs.canStop(hidden),false);
    assert.equal(jobs.count([hidden]),0);
  }
});
test("starts reserve one slot per ticket during the first status read", () => {
  const jobs = new LocalJobs();
  assert.equal(jobs.canStart(first,[first,second]),true);
  jobs.starting.add(first.id);
  assert.equal(jobs.canStart(second,[first,second]),false);
  jobs.configure(3);
  assert.equal(jobs.canStart(second,[first,second]),false);
  jobs.configure(2);
  assert.equal(jobs.canStart(first,[first,second]),false);
  assert.equal(jobs.canStart(second,[active,second]),true);
  assert.equal(jobs.count([active,second]),1);
  jobs.starting.add(second.id);
  assert.equal(jobs.count([active,second]),2);
  assert.equal(jobs.canStop(active),true);
  jobs.stopping.add(active.runID);
  assert.equal(jobs.canStop(active),false);
  assert.equal(jobs.canStop({...active,runID:"next"}),true);
  assert.equal(jobs.canStop({...active,status:"review"}),false);
  assert.equal(jobs.canStart({...first,status:"accepted"},[]),false);
});
