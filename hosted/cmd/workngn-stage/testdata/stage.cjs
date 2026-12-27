// Start the actual disposable CLI. Only non-secret comparison references
// reach the simulated terminal. Never print request or response contents.
const { spawn, spawnSync } = require("node:child_process");
const { once } = require("node:events");
const { createInterface } = require("node:readline");
const tls = require("node:tls");
const { chromium, webkit } = require("@playwright/test");
const [bin, pg] = process.argv.slice(2);
const env={PATH:"/usr/bin:/bin",PGHOST:"blocked.invalid"};
const local=process.argv[4]==="local";
let child, finished, lines;
function launch(...args) {
  child=spawn(bin,["-pg-bin",pg,...args],{env});
  finished=once(child,"exit");
  lines=createInterface({input:child.stdout})[Symbol.asyncIterator]();
}
async function stop() {
  await Promise.all(browsers.splice(0).map(b=>b.close()));
  if(!child)return;
  if(child.exitCode===null)child.stdin.end("quit\n");
  const [status]=await finished;
  child=null;
  check(status===0);
}
let phase = "startup";
const check = ok => { if (!ok) throw Error("check failed"); };
async function waitFor(prefix) {
  for (;;) {
    let timer;
    try {
      const deadline = new Promise((_, reject) => { timer=setTimeout(()=>reject(Error("timeout")),15000); });
      const {value,done} = await Promise.race([lines.next(),deadline]);
      check(!done);
      if (value.startsWith(prefix)) return value;
    } finally { clearTimeout(timer); }
  }
}
const button = (p,name) => p.getByRole("button",{name,exact:true});
const click = (p,name) => button(p,name).click();
const form = (p,name) => p.locator("form").filter({has:button(p,name)});
async function fill(p,label,fields) {
  for(const [name,value] of Object.entries(fields)) await form(p,label).locator("[name="+name+"]").fill(value);
}
const browsers = [];
async function open(type,width,url){
  const browser = await type.launch({headless:true});
  browsers.push(browser);
  const page = await browser.newPage({ignoreHTTPSErrors:true,viewport:{width,height:800}});
  page.setDefaultTimeout(6000);
  await page.route("**/*",route => new URL(route.request().url()).origin===url.origin ? route.continue() : route.abort());
  const response=await page.goto(url.href);
  check(response.ok());
  await button(page,"Sign in").waitFor();
  return page;
}
async function pair(page,account,blocked) {
  phase="compare pairing reference in "+page.viewportSize().width;
  await button(page,"Sign in").press("Enter");
  phase="open pairing dialog "+page.viewportSize().width;
  const dialog=page.getByRole("dialog");
  const ref=await dialog.locator("code").textContent();
  check(/^[a-f0-9]{16}$/.test(ref));
  const terminal=await waitFor("Browser reference ");
  check(terminal.split(" ")[2]===ref);
  check(await page.evaluate(()=>!localStorage.length&&!sessionStorage.length&&!document.cookie&&!location.hash));
  if(process.env.TEAM_SCREENSHOTS) await page.screenshot({
    path:process.env.TEAM_SCREENSHOTS+"/approval-"+page.viewportSize().width+".png",mask:[dialog.locator("code")]});
  if(account===null){
    phase="cancel pending sign-in";
    await page.keyboard.press("Escape");
    await dialog.waitFor({state:"detached"});
    return;
  }
  if(blocked){
    child.stdin.write("approve "+ref+" "+blocked+"\n");
    await waitFor("No change.");
  }
  if(!account){
    child.stdin.write("deny "+ref+"\n");
    phase="close declined prompt";
    await click(page,"Close");
    await dialog.waitFor({state:"detached"});
    await button(page,"Sign in").waitFor();
    return;
  }
  phase="operator approval";
  child.stdin.write("approve "+ref+" "+account+"\n");
  await button(page,"Create workspace").waitFor();
  check(await page.evaluate(()=>!localStorage.length&&!sessionStorage.length&&!document.cookie));
}
async function restart(workspaceID,owner,root,original) {
  const dir=root+"/history", archive=root+"/copy", restored=root+"/restored";
  const admin=(args,ok=true)=>{
    const result=spawnSync(bin,["-pg-bin",pg,...args],{env,timeout:25000,input:""});
    check(result.status!==null && (result.status===0)===ok);
  };
  phase="create durable reaction";
  await click(owner,"+ New channel");
  await fill(owner,"Create channel",{name:"general"});
  await click(owner,"Create channel");
  await fill(owner,"Send",{body:"Schedule confirmed"});
  await click(owner,"Send");
  await button(owner,"Like, 0").press("Space");
  await owner.locator('.reactions [aria-pressed="true"]').waitFor();
  phase="create durable ticket";
  await click(owner,"Tickets");
  await click(owner,"New ticket");
  await owner.getByLabel("Unique ticket ID").fill("UX-42");
  await owner.getByLabel("Ticket text").fill("Verify the schedule.");
  await click(owner,"Create ticket");
  await button(owner,"Update details").waitFor();
  admin(["-local","open","-dir",dir],false);
  await stop();

  async function reopen(folder){
    launch("-local","open","-dir",folder);
    const url=new URL(await waitFor("https://"));
    check(url.hostname!==original.hostname);
    const a=await open(chromium,1280,url);
    const b=await open(webkit,390,url);
    await pair(a,"alice","unknown");
    await a.locator("#choices button").press("Enter");
    await button(a,"Like, 1").waitFor();
    check(await button(a,"Like, 1").getAttribute("aria-pressed")==="true");
    await click(a,"Tickets");
    await a.getByText("UX-42",{exact:true}).first().waitFor();
    return [a,b];
  }
  phase="normal restart";
  const [a,b]=await reopen(dir);
  await pair(b,"bob");
  await b.locator("#choices button").press("Enter");
  await click(b,"Direct messages");
  await b.locator(".direct-choices button[data-peer]").press("Enter");
  await b.locator("#messages").getByText("Yes, from noon.",{exact:true}).waitFor();
  await stop();
  phase="backup and suspension";
  admin(["-local","backup","-dir",dir,"-archive",archive]);
  admin(["-local","disable","-dir",dir,"-accounts","bob"]);
  const [,blocked]=await reopen(dir);
  await pair(blocked,"","bob");
  await stop();
  phase="restore requires independent grants";
  const restore=["-local","restore","-archive",archive,"-closed","-"];
  admin([...restore,"-dir",root+"/ownerless","-grants",workspaceID+":bob:member"],false);
  admin(["-local","open","-dir",root+"/ownerless"],false);
  admin([...restore.slice(0,-1),"bob","-dir",restored,"-grants",workspaceID+":alice:owner"]);
  admin(["-local","enable","-dir",restored,"-accounts","bob"],false);
  const [,disabled]=await reopen(restored);
  await pair(disabled,"","bob");
  await stop();
  phase="reconciliation without direct message continuity";
  const fresh=root+"/reconciled";
  admin([...restore,"-dir",fresh,"-grants",workspaceID+":alice:owner,"+workspaceID+":bob:member"]);
  const [,member]=await reopen(fresh);
  await pair(member,"bob");
  await member.locator("#choices button").press("Enter");
  await click(member,"Direct messages");
  await member.locator(".direct-choices button[data-peer]").press("Enter");
  await member.getByText("No direct messages yet.",{exact:true}).waitFor();
  check(!(await member.locator("#messages").textContent()).includes("Thursday"));
  phase="close account and preserve closure across restore";
  await click(member,"Workspaces");
  await click(member,"Review account closure");
  await member.getByLabel("Type CLOSE to confirm").fill("CLOSE");
  await click(member,"Permanently close account");
  await member.getByText("Team account closed.",{exact:false}).waitFor();
  await stop();
  const closedCopy=root+"/closed-copy";
  admin(["-local","backup","-dir",fresh,"-archive",closedCopy]);
  admin(["-local","restore","-dir",root+"/invalid-regrant","-archive",closedCopy,
    "-closed","-","-grants",workspaceID+":alice:owner,"+workspaceID+":bob:member"],false);
  const [,closed]=await reopen(fresh);
  await pair(closed,"","bob");
  await stop();
}
async function exercise(){
  const root=process.argv[5];
  if(local){
    const result=spawnSync(bin,["-pg-bin",pg,"-local","init","-dir",root+"/history","-accounts","alice,bob"],{env});
    check(result.status===0);
    launch("-local","open","-dir",root+"/history");
  }else launch();
  const fp=(await waitFor("Certificate SHA-256 ")).split(" ").pop();
  const url=new URL(await waitFor("https://"));
  check(/^stage-[a-z0-9]+\.localhost$/.test(url.hostname)&&url.pathname==="/team/"&&!url.search&&!url.hash);
  phase="check certificate";
  const socket=tls.connect({host:"127.0.0.1",port:Number(url.port),servername:url.hostname,rejectUnauthorized:false});
  await once(socket,"secureConnect");
  check(socket.getPeerCertificate().fingerprint256.replaceAll(":","").toLowerCase()===fp);
  socket.destroy();
  phase="open Chromium";
  const owner=await open(chromium,1280,url);
  phase="open WebKit";
  const guest=await open(webkit,390,url);
  await pair(owner,null);
  await pair(owner);
  await pair(owner,"alice");
  await pair(guest,"bob");
  phase="cookie scope";
  for(const p of [owner,guest]){
    for(const host of ["127.0.0.1","localhost","other.localhost"]){
      const cookies=await p.context().cookies("https://"+host+":9443/");
      check(cookies.length===0);
    }
  }
  phase="create workspace";
  await fill(owner,"Create workspace",{name:"Volunteer schedule"});
  await click(owner,"Create workspace");
  await button(owner,"Create channel").waitFor();
  await click(owner,"People");
  phase="invitation";
  const workspaceID=(await owner.locator(".workspace-reference").textContent()).split(" · ")[1];
  await click(guest,"Request an invitation");
  await fill(guest,"Create request",{workspaceID});
  await click(guest,"Create request");
  const code=await guest.locator(".request-code").textContent();
  await fill(owner,"Review request",{code});
  await click(owner,"Review request");
  check(await owner.locator(".confirmation").textContent()===await guest.locator(".confirmation").textContent());
  await owner.getByRole("checkbox").check();
  await owner.getByLabel("Access").selectOption("member");
  await click(owner,"Confirm invitation");
  await button(owner,"Revoke invitation").waitFor();
  const inviteID=await owner.locator("code").last().textContent();
  await click(guest,"Back to workspaces");
  await fill(guest,"Review invitation",{workspaceID,inviteID});
  await click(guest,"Review invitation");
  await click(guest,"Accept invitation");
  await click(guest,"People");
  await guest.locator("#roster li").nth(1).waitFor();
  phase="direct conversation";
  for (const p of [owner,guest]) {
    await click(p,"Direct messages");
    await p.locator(".direct-choices button[data-peer]").press("Enter");
    await p.locator("#composer textarea").waitFor();
  }
  for (const [sender,recipient,body] of [[owner,guest,"Can you cover Thursday?"],[guest,owner,"Yes, from noon."]]) {
    await sender.locator("#composer textarea").fill(body);
    await click(sender,"Send direct message");
    for (const p of [sender,recipient]) {
      await p.locator("#messages").getByText(body,{exact:true}).waitFor({timeout:10000});
    }
  }
  if(local)return restart(workspaceID,owner,root,url);
  phase="runner controls";
  await require("./runner.cjs")({owner,guest,workspaceID,url,fp,button,click,step:value=>{phase=value}});
  phase="session recovery";
  await guest.reload();
  await guest.locator("#choices button").waitFor();
  await click(guest,"Sign out");
  await pair(guest,"charlie");
  await guest.locator("#choices p").waitFor();
  check((await guest.locator("#choices button").count())===0);
  await click(guest,"Sign out");
  await pair(guest,"bob");
  await guest.locator("#choices button").waitFor();
  for(const p of [guest,owner]) {
    await click(p,"Sign out");
    await button(p,"Sign in").waitFor();
  }
}
(async()=>{
 try{ await exercise(); }
 catch(error){console.error("Stopped at",phase,error.name,error.message.match(/net::ERR_[A-Z_]+/)?.[0] || "");process.exitCode=1;}
 finally{
  try{await stop()}catch{console.error("Service cleanup failed");process.exitCode=1;}
 }
})();
