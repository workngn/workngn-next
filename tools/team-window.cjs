// Mac transport and the packaged team page against disposable staging.
// Never print the reference, answers, identities, URLs or session data.
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const { createInterface } = require("node:readline");
const { pathToFileURL } = require("node:url");
const { chromium, webkit } = require("@playwright/test");
const [stage,pg,team,file] = process.argv.slice(2);
const env = { PATH: "/usr/bin:/bin", PGHOST:"blocked.invalid" };
const service = spawn(stage,["-pg-bin",pg],{env});
const stopped = once(service,"exit");
const lines = createInterface({input:service.stdout})[Symbol.asyncIterator]();
const contexts=[];
let phase = "startup";
function check(ok) { if (!ok) throw Error(); }
async function waitFor(prefix) {
  for (;;) {
    let timer;
    try {
      const deadline = new Promise((_,reject)=> { timer=setTimeout(reject,15000); });
      const {value,done}=await Promise.race([lines.next(),deadline]);
      check(!done);
      if (value.startsWith(prefix)) return value;
    } finally { clearTimeout(timer); }
  }
}
const button = (page,name) => page.getByRole("button",{name,exact:true});
const click = (page,name) => button(page,name).click();
async function fill(page,label,fields) {
  const form=page.locator("form").filter({has:button(page,label)});
  for (const [name,value] of Object.entries(fields)) await form.locator("[name="+name+"]").fill(value);
}
async function open(type,width,address,fingerprint) {
  phase = "verify server";
  const child=spawn(team,[],{env});
  const exit=once(child,"exit");
  const pending=new Map();
  const browser=await type.launch({headless:true});
  contexts.push(async()=>{ await browser.close(); child.stdin.end(); await exit; });
  const page=await browser.newPage({viewport:{width,height:800}});
  page.setDefaultTimeout(8000);
  let external=false;
  const resource=pathToFileURL(file).href;
  page.on("request",req=>{if(req.url()!==resource)external=true;});
  await page.route("**/*",route => route.request().url()===resource ? route.continue() : route.abort());
  const reader=createInterface({input:child.stdout});
  child.stdin.write(JSON.stringify({address,fingerprint})+"\n");
  const [hello]=await Promise.race([once(reader,"line"),exit]);
  check(hello && JSON.parse(hello).Status===200);
  reader.on("line",line=>{
    const {ID,Status,Body}=JSON.parse(line);
    pending.get(ID)?.({status:Status,body:Body});
    pending.delete(ID);
  });
  await page.exposeFunction("sendLocal",message=>{
    child.stdin.write(JSON.stringify(message)+"\n");
    if(!message.cancel)return new Promise(resolve=>pending.set(message.id,resolve));
  });
  await page.addInitScript(()=> {
    window.webkit={messageHandlers:{workngnLocalTeam:{postMessage:data=>window.sendLocal(data)}}};
  });
  phase="load local resources "+type.name();
  await page.goto(resource);
  await button(page,"Sign in").waitFor();
  check(!external && await page.evaluate(()=>isSecureContext && document.styleSheets.length===1 && !document.cookie));
  return page;
}
async function pair(page,account) {
  phase="pair "+page.viewportSize().width;
  await button(page,"Sign in").press("Enter");
  const dialog=page.getByRole("dialog");
  const ref=await dialog.locator("code").textContent();
  check(/^[a-f0-9]{16}$/.test(ref));
  check((await waitFor("Browser reference ")).split(" ")[2]===ref);
  if (account===null) {
    await page.keyboard.press("Escape");
    await dialog.waitFor({state:"detached"});
    return;
  }
  service.stdin.write(account ? "approve "+ref+" "+account+"\n" : "deny "+ref+"\n");
  if(!account){
    await click(page,"Close");
    await button(page,"Sign in").waitFor();
    return;
  }
  await button(page,"Create workspace").waitFor();
  check(await button(page,"Review account closure").count()===0);
  check(await page.evaluate(()=>!localStorage.length&&!sessionStorage.length&&!document.cookie));
}
async function exercise(){
  const fp=(await waitFor("Certificate SHA-256 ")).split(" ").pop();
  const url=await waitFor("https://");
  const owner=await open(chromium,1280,url,fp);
  const guest=await open(webkit,390,url,fp);
  await pair(owner,null);
  await pair(owner);
  await pair(owner,"alice");
  await pair(guest,"bob");
  phase="create workspace";
  await fill(owner,"Create workspace",{name:"Volunteer schedule"});
  await click(owner,"Create workspace");
  await button(owner,"Create channel").waitFor();
  await click(owner,"People");
  await owner.locator("#roster").waitFor();
  check(await button(owner,"Manage ownership").count()===0);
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
  phase="linked channel reply";
  await click(owner,"+ New channel");
  await fill(owner,"Create channel",{name:"schedule"});
  await click(owner,"Create channel");
  await fill(owner,"Send",{body:"Where do we meet?"});
  await click(owner,"Send");
  await click(owner,"Reply");
  phase="mention a teammate";
  await click(owner,"Mention a member");
  const picker=owner.getByRole("combobox",{name:"Find a member"});
  await picker.press("ArrowDown");
  await picker.press("Enter");
  await fill(owner,"Send reply",{body:"By the library."});
  await click(owner,"Send reply");
  await owner.locator(".reply .mention").waitFor();
  await click(guest,"Mentions");
  await guest.locator(".mention-result").press("Enter");
  await guest.locator(".reply:focus .mention").waitFor();
  phase="channel reactions";
  await owner.locator(".reply").getByRole("button",{name:"Like, 0"}).press("Space");
  await owner.locator('.reply [aria-pressed="true"]').waitFor();
  await guest.locator(".reply .attribution").waitFor({timeout:10000});
  await guest.locator(".reply").getByRole("button",{name:"Like, 1"}).press("Enter");
  await guest.locator(".reply").getByRole("button",{name:"Like, 2"}).waitFor();
  await guest.locator(".reply").getByRole("button",{name:"Like, 2"}).press("Space");
  await guest.locator(".reply").getByRole("button",{name:"Like, 1"}).waitFor();
  phase="linked ticket";
  await owner.locator(".reply").getByRole("button",{name:"Make ticket"}).press("Enter");
  await fill(owner,"Create ticket",{body:"Check library hours"});
  await click(owner,"Create ticket");
  await click(owner,"Open conversation");
  await owner.locator(".reply .linked-ticket").press("Enter");
  await owner.locator(".text").filter({hasText:"Check library hours"}).waitFor();
  await click(owner,"Open conversation");
  await owner.locator(".reply:focus .linked-ticket").waitFor();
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
  for (const p of [owner,guest]) {
    check(await p.locator(".reactions").count()===0 && await p.locator(".linked-ticket").count()===0 && !(await p.locator("#messages").textContent()).includes("Check library hours"));
  }
  phase="session resume";
  await guest.reload();
  await guest.locator("#choices button").press("Enter");
  await click(guest,"Direct messages");
  await guest.locator(".direct-choices button[data-peer]").press("Enter");
  await guest.locator("#messages").getByText("Yes, from noon.",{exact:true}).waitFor();
  phase="revoke access";
  await click(owner,"People");
  await fill(owner,"Review removal",{recipientIssuer:"local.staging",recipientID:"bob"});
  await click(owner,"Review removal");
  await click(owner,"Remove member");
  await owner.getByText("Member removed.",{exact:true}).waitFor();
  await guest.locator("#messages").waitFor({state:"detached",timeout:12000});
  check(!(await guest.locator("body").textContent()).includes("Thursday"));
  for(const page of [owner,guest]) {
    phase="sign out";
    await click(page,"Sign out");
    await button(page,"Sign in").waitFor();
    await page.reload();
    await button(page,"Sign in").waitFor();
  }
  console.log("Mac local team transport, approval, messaging, resume, revocation and sign-out passed");
}
(async()=>{
  try { await exercise(); }
  catch(error){console.error("Stopped at",phase,error?.name);process.exitCode=1;}
  finally{
    await Promise.all(contexts.map(fn=>fn()));
    if(service.exitCode===null)service.stdin.end("quit\n");
    if((await stopped)[0]!==0)process.exitCode=1;
  }
})();
