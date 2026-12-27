// Optional Mac smoke. Run node tools/offline-jobs.cjs from the source root
// with @playwright/test and its Chromium and WebKit browsers already installed.
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { createInterface } = require("node:readline");

async function check(engine, root, binary) {
  const repo = path.join(root, "repo");
  const gate = path.join(root, "gate");
  for (const dir of [root,repo,gate]) fs.mkdirSync(dir, { mode:0o700 });
  const env = { HOME:root, TMPDIR:root, PATH:"/usr/bin:/bin", GIT_CONFIG_NOSYSTEM:"1", GIT_CONFIG_GLOBAL:"/dev/null" };
  const git = (...args) => execFileSync("/usr/bin/git",args,{cwd:repo,env,encoding:"utf8"});
  git("init","-q","-b","main");
  const write = (file,content) => fs.writeFileSync(path.join(repo,file),content);
  write("a","start");
  git("add","a");
  git("-c","user.email=fixture@example.invalid","-c","user.name=Fixture","commit","-qm","fixture");
  const head = git("rev-parse","HEAD").trim();
  write("a","staged");
  git("add","a");
  write("a","unstaged");
  write("b","untracked");
  const tree = () => [git("status","--porcelain"),git("diff"),git("diff","--cached"),
    fs.readFileSync(path.join(repo,"b"),"utf8"),git("rev-parse","HEAD")];
  const original = tree();

  // Gate only the disposable helper's Git read-tree. The runner uses a fresh
  // HOME and drops extra environment variables, so use the shim's directory.
  fs.writeFileSync(path.join(root,"git"), `#!/bin/sh
case " $* " in
  *' read-tree '*)
    mark="$(dirname "$0")/gate/$$"
    printf '%s\\n' "$GIT_INDEX_FILE" > "$mark"
    while [ ! -f "$mark.done" ]; do
      [ "$PPID" -gt 1 ] && kill -0 "$PPID" 2>/dev/null || exit 1
      /bin/sleep 0.05
    done;;
esac
exec /usr/bin/git "$@"
`, {mode:0o700});

  let child, origin;
  async function start(...options) {
    const personal = options[0] === "personal";
    const args = personal ? ["-data",path.join(root,"personal")] : ["-repo",repo,"-data",path.join(root,"data")];
    if (personal) options = [];
    child = spawn(binary,[...args,"-listen","127.0.0.1:0",...options],
      { cwd:root, env:{...env,PATH:root+":"+env.PATH}, detached:true, stdio:["ignore","ignore","pipe"] });
    const lines = createInterface({input:child.stderr});
    for await (const line of lines) {
      const match = line.match(/http:\/\/127\.0\.0\.1:\d+/);
      if (match) { origin=match[0]; return; }
    }
    throw Error("The disposable Git workspace did not start.");
  }
  async function stop(signal) {
    if (child && child.exitCode===null && child.signalCode===null && child.pid) {
      const done = once(child,"exit");
      process.kill(-child.pid,signal);
      await done;
    }
  }
  const state = async () => (await fetch(origin+"/api/state")).json();
  const browser = await engine.launch();
  try {
    await start("-local-jobs","2");
    const {workspaceID,localJobLimit} = await state();
    assert.equal(localJobLimit,2);
    for (const title of ["Review onboarding","Improve navigation","Project recovery","Help and support"]) {
      const res = await fetch(origin+"/api/tickets",{
        method:"POST", headers:{"Origin":origin,"Content-Type":"application/json","X-Workspace-ID":workspaceID},
        body:JSON.stringify({title,provider:"demo",description:"A sample offline request"}),
      });
      assert(res.ok);
      await res.json();
    }
    await exercise(browser,engine,origin,gate,head);
    const result = (await state()).tickets;
    assert.deepEqual(result.map(t=>t.status),["accepted","accepted","running","running"]);
    assert.notEqual(result[0].commit,result[1].commit);
    assert.equal(git("branch","--list","workngn/*").trim().split("\n").length,2);
    assert.deepEqual(tree(),original);
    // Kill only this fixture's isolated process group. Restart with the default.
    await stop("SIGKILL");
    await start();
    const restored = await state();
    assert.equal(restored.localJobLimit,1);
    assert.deepEqual(restored.tickets.map(t=>t.status),["accepted","accepted","failed","failed"]);
    assert.deepEqual(restored.tickets.map(t=>t.runID),result.map(t=>t.runID));
    assert.deepEqual(tree(),original);
    console.log(engine.name(),"offline jobs, selection, acceptance and recovery passed");
    await stop("SIGKILL");
    await start("-local-jobs","2");
    const goals = require("./goal-dispatch.cjs");
    await goals(browser, engine, origin, gate);
    assert.deepEqual(tree(),original);
    await stop("SIGKILL");
    await start("personal");
    await goals(browser, engine, origin);
  } finally {
    await stop("SIGKILL");
    await browser.close();
  }
}

async function exercise(browser,engine,origin,gate,head) {
  const errors=[],cancelled=[],marks=new Set();
  async function windowForTest() {
    const page=await browser.newPage({viewport:{width:engine===webkit?390:1380,height:840}});
    page.setDefaultTimeout(7000);
    page.on("pageerror",error=>errors.push(error.message));
    await page.route("**/*",r=>{
      const req=r.request(),url=new URL(req.url());
      if(url.origin!==origin) return r.abort();
      if(req.headers()["x-workngn-owner"]) errors.push("unexpected owner credential");
      if(url.pathname.endsWith("/cancel")) cancelled.push(req.postDataJSON().runID);
      return r.continue();
    });
    return page;
  }
  async function marker() {
    let file;
    await expect.poll(()=>{
      file=fs.readdirSync(gate).find(n=>/^\d+$/.test(n)&&!marks.has(n));
      return Boolean(file);
    }).toBeTruthy();
    marks.add(file);
    return path.join(gate,file);
  }
  const button=(p,name)=>p.getByRole("button",{name,exact:true});
  async function open(p,id) {
    await p.goto(origin+"/#WNG-"+id);
    await expect(p.locator(".ticket-meta code")).toHaveText("WNG-"+id);
  }
  async function run(p,id,retry=false) {
    await open(p,id);
    await button(p,retry?"Retry demo":"Run demo").focus();
    await p.keyboard.press("Enter");
    const file=await marker();
    await button(p,"Stop this job").waitFor();
    const [agent,runID,base]=await p.locator(".job-details dd").allTextContents();
    assert.equal(base,head);
    assert(runID.length>0);
    return {file,agent,runID};
  }
  const release=job=>fs.writeFileSync(job.file+".done","");
  async function accept(p) {
    await button(p,"Accept result").click();
    await p.locator("#confirm").click();
    await expect(p.locator(".ticket-meta")).toContainText("Accepted");
  }

  const first=await windowForTest(),second=await windowForTest();
  const a=await run(first,1);
  await first.locator(".run-log summary").click();
  const b=await run(second,2);
  assert.notEqual(a.agent,b.agent);
  assert.notEqual(a.runID,b.runID);
  assert.notEqual(fs.readFileSync(a.file,"utf8"),fs.readFileSync(b.file,"utf8"));
  await expect(first.locator("#job-count")).toContainText("2 of 2");
  await expect(first.locator(".run-log pre")).toBeVisible();
  if (process.env.JOB_SCREENSHOTS) await second.screenshot({path:path.join(process.env.JOB_SCREENSHOTS,"jobs-"+engine.name()+".png")});
  await open(second,3);
  await expect(second.locator("#ticket")).toContainText("Nothing is queued");
  await expect(button(second,"Run demo")).toHaveCount(0);
  await button(first,"Stop this job").click();
  await button(first,"Retry demo").waitFor();
  assert.deepEqual(cancelled,[a.runID]);
  const retry=await run(first,1,true);
  assert.notEqual(retry.runID,a.runID);
  release(retry);
  await button(first,"Accept result").waitFor();
  const patch=first.locator(".patch pre");
  await patch.focus();
  const selected=await patch.evaluate(el=>{
    const r=document.createRange();
    r.selectNodeContents(el);
    const s=getSelection();
    s.removeAllRanges();
    s.addRange(r);
    return s.toString();
  });
  assert(selected.includes("Review onboarding"));
  release(b);
  await expect(first.locator("#job-count")).toContainText("0 of 2");
  await expect(patch).toBeFocused();
  assert.equal(await first.evaluate(()=>getSelection().toString()),selected);
  await accept(first);
  await open(second,2);
  await accept(second);
  await run(first,3);
  await run(second,4);
  await first.goto(origin+"/#new");
  const draft=first.locator("#description");
  await draft.fill("keep this draft");
  await draft.evaluate(el=>el.setSelectionRange(1,7));
  await first.waitForResponse(r=>r.url()===origin+"/api/state");
  await expect(draft).toBeFocused();
  assert.deepEqual(await draft.evaluate(el=>[el.selectionStart,el.selectionEnd]),[1,7]);
  assert.deepEqual(errors,[]);
}

(async()=>{
  const root=fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(),"offline-jobs-")));
  try {
    const binary=path.join(root,"workngn");
    execFileSync("go",["build","-o",binary,"."],{env:{...process.env,GOPROXY:"off",GOTOOLCHAIN:"local"}});
    for (const engine of [chromium,webkit]) await check(engine,path.join(root,engine.name()),binary);
  } finally { fs.rmSync(root,{recursive:true,force:true}); }
})().catch(error=>{console.error(error);process.exitCode=1;});
