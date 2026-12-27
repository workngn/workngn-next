const {spawn,execFileSync} = require("node:child_process");
const {once} = require("node:events");
const fs = require("node:fs/promises");
const {createInterface} = require("node:readline");
const {expect}=require("@playwright/test");

module.exports = async function({owner,guest,workspaceID,url,fp,button,click,step}){
  const [binary,dir] = process.argv.slice(4);
  const cwd=dir+"/local-checkout";
  const env={PATH:"/usr/bin:/bin", HOME:dir, GIT_CONFIG_NOSYSTEM:"1",GIT_CONFIG_GLOBAL:"/dev/null"};
  const init=async()=>{
    await fs.mkdir(cwd,{mode:0o700});
    execFileSync("git",["init","-q","--template="],{cwd,env,stdio:"ignore"});
    await fs.writeFile(cwd+"/.git/hooks-test","private synthetic data");
  };
  step("init runner fixture");
  await init();
  const location=url.origin+"/runners/";
  step("guest access");
  await guest.goto(location);
  await expect(guest.locator("#notice")).toContainText("workspace owner");
  await expect(guest.locator("article")).toHaveCount(0);
  await guest.goto(url.href);
  step("prepare checklist ticket");
  const text="Check <button> labels.\nVerify the mobile layout.";
  await click(owner,"Tickets");
  await click(owner,"New ticket");
  await owner.getByLabel("Unique ticket ID").fill("UX-41");
  await owner.getByLabel("Ticket text").fill(text);
  await click(owner,"Create ticket");
  await button(owner,"Update details").waitFor();
  step("owner access");
  await owner.goto(location);
  await expect(owner.locator("#scope")).toContainText(workspaceID);
  const shot=async label=>{
    expect(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBeTruthy();
    if(process.env.TEAM_SCREENSHOTS) await owner.screenshot({
      path:process.env.TEAM_SCREENSHOTS+"/runner-"+label+".png",
      fullPage:true, maskColor:"#e4e6eb", mask:[owner.locator("#scope, article > p:first-of-type")],
    });
  };
  const launch=(pin=fp)=>spawn(binary,["-stage",url.href,"-fingerprint",pin,
    "-workspace",workspaceID,"-project","design-kit"],{cwd,env});
  step("mismatched pin");
  const invalid=launch("0".repeat(64));
  const failed=once(invalid,"exit");
  invalid.stdin.write("enroll design-kit\n");
  expect((await failed)[0]).not.toBe(0);
  await click(owner,"Refresh status");
  await expect(owner.locator("#notice")).toContainText("No connected");
  for (const scenario of ["revoke","replace","local","review","deny"]){
    step("runner "+scenario);
    const probe=launch();
    const exit=once(probe,"exit");
    const lines=createInterface({input:probe.stdout})[Symbol.asyncIterator]();
    async function line(prefix){
      for (;;) {
        let timer;
        try{
          const timeout=new Promise((_,reject)=>{timer=setTimeout(()=>reject(Error("timeout")),7000)});
          const row=await Promise.race([lines.next(),timeout]);
          if(row.done||row.value.includes(cwd)) throw Error("unexpected runner output");
          if(row.value.startsWith(prefix))return row.value;
        }finally{clearTimeout(timer);}
      }
    }
    try{
      await line("If you own");
      await owner.setViewportSize({width:scenario==="replace"||scenario==="review"?390:1280,height:800});
      await click(owner,"Refresh status");
      await expect(owner.locator("article")).toHaveCount(0);
      probe.stdin.write("enroll design-kit\n");
      const ref=(await line("Comparison reference ")).split(" ").pop();
      await click(owner,"Refresh status");
      await expect(owner.locator("article h2")).toHaveText("design-kit");
      await shot(scenario+"-pending");
      const input=owner.getByLabel("Full reference from the runner terminal");
      await input.fill("incorrect");
      await input.press("Enter");
      await expect(input).toBeFocused();
      await input.fill(ref);
      await input.press("Enter");
      await line("Enrolled. An offline checklist");
      await expect(owner.locator("article")).toContainText("Enrolled");
      await shot(scenario+"-connected");
      step("ticket "+scenario);
      await button(owner,"Choose ticket").press("Enter");
      await owner.getByLabel("Choose a ticket").selectOption("0");
      await expect(owner.locator(".snapshot pre")).toHaveText(text);
      await expect(owner.locator(".snapshot button")).toHaveCount(0);
      const version=(await owner.locator(".snapshot p").textContent()).slice(8);
      await shot(scenario+"-offer");
      await button(owner,"Offer this version").press("Enter");
      await line('Ticket ID "UX-41"');
      await line("Version "+version);
      await line('Ticket text "Check <button> labels.\\nVerify the mobile layout."');
      const id=(await line("Request ID ")).split(" ").pop();
      await expect(owner.locator("article h3")).toHaveText("Waiting for local approval");
      if(scenario==="deny"){
        probe.stdin.write("deny "+id+"\n");
        await line("Request ended: denied");
        await click(owner,"Refresh status");
        await expect(owner.locator("article h3")).toHaveText("The operator declined");
        await expect(owner.locator("pre")).toHaveCount(0);
      }
      if(scenario==="review"){
        probe.stdin.write("approve unrelated\n");
        await line("No action.");
        probe.stdin.write("approve "+id+"\n");
        await line("Checklist ready");
        await click(owner,"Refresh status");
        await expect(owner.locator("article h3")).toHaveText("Review checklist");
        await expect(owner.locator("article pre").last()).toContainText("[ ] Check <button> labels.");
        await shot("checklist");
        await button(owner,"Mark reviewed").press("Enter");
        await line("Request ended: reviewed");
        await expect(owner.locator("article h3")).toHaveText("Reviewed");
        step("review remains private");
        await guest.locator("#choices button").click();
        await click(guest,"Tickets");
        await guest.locator(".ticket-card").first().click();
        await button(guest,"Reload ticket").waitFor();
        await expect(guest.locator(".checklist-history")).toHaveCount(0);
        await expect(guest.locator(".panel > .text")).toHaveText(text);
        step("explicit owner save");
        await expect(button(owner,"Save to ticket")).toBeDisabled();
        await owner.getByRole("checkbox").press("Space");
        await shot("save-confirmation");
        await button(owner,"Save to ticket").press("Enter");
        await line("Request ended: saved");
        await expect(owner.locator("article h3")).toHaveText("Saved to ticket");
        await expect(owner.locator("pre")).toHaveCount(0);
        step("member history");
        await button(guest,"Reload ticket").press("Enter");
        const history=guest.locator(".checklist-history");
        await expect(history.locator("summary")).toHaveText(/Current version/);
        await history.locator("summary").press("Enter");
        await expect(history).toContainText(version);
        await expect(history).toContainText("Saved by a workspace owner");
        await expect(history.locator(".text")).toContainText("[ ] Check <button> labels.");
        await expect(history.locator(".text button")).toHaveCount(0);
        await expect(guest.locator(".panel > .text")).toHaveText(text);
        await expect(guest.locator(".ticket-activity li")).toHaveCount(1);
        await history.scrollIntoViewIfNeeded();
        if(process.env.TEAM_SCREENSHOTS)await guest.screenshot({path:process.env.TEAM_SCREENSHOTS+"/saved-mobile.png"});
      }
      if(["revoke","deny","review"].includes(scenario)){
        await button(owner,"Revoke connection").press("Enter");
        await line("Enrollment ended");
      }else if(scenario==="local"){
        probe.stdin.write("\n");
        await line("Enrollment ended");
      }else{
        await fs.rename(cwd,cwd+"-old");
        await init();
      }
      let timer;
      try{
        const timeout=new Promise((_,reject)=>{timer=setTimeout(()=>reject(Error("still active")),7000);});
        const [status]=await Promise.race([exit,timeout]);
        expect(status).toBe(scenario==="replace"?1:0);
      }finally{clearTimeout(timer);}
      await click(owner,"Refresh status");
      await expect(owner.locator("#notice")).toContainText("No connected");
    }finally{
      if(probe.exitCode===null)probe.kill("SIGKILL");
      await exit;
    }
  }
  step("saved history after revocation and later edit");
  await button(guest,"Edit ticket").press("Enter");
  await guest.getByLabel("Ticket text").fill("Schedule a second review.");
  await click(guest,"Save changes");
  await expect(guest.locator(".checklist-history summary")).toHaveText(/Earlier version/);
  await owner.setViewportSize({width:1280,height:800});
  await owner.goto(url.href);
  await owner.locator("#choices button").click();
  await click(owner,"Tickets");
  await owner.locator(".ticket-card").first().click();
  const history=owner.locator(".checklist-history");
  await expect(history.locator("summary")).toHaveText(/Earlier version/);
  await history.locator("summary").press("Enter");
  await expect(history).toContainText("Saved by a workspace owner · You");
  await expect(history.locator(".text")).toContainText("[ ] Check <button> labels.");
  await expect(owner.locator(".panel > .text")).toHaveText("Schedule a second review.");
  await history.scrollIntoViewIfNeeded();
  if(process.env.TEAM_SCREENSHOTS)await owner.screenshot({path:process.env.TEAM_SCREENSHOTS+"/saved-earlier.png"});
};
