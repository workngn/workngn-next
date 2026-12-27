const test = require("node:test");
const assert = require("node:assert/strict");
const { checklistLines, planPanel, planError, removeTask } = require("../workspace/plans.js");

test("accepted checklist preserves message order and separates questions and notes", () => {
  const state = { messages: [{id:"one",body:" Who？\n\n Why?\n Review "}, {id:"two",body:"Write\nمتى؟"}] };
  const check = { input:{messageIDs:["two","one"],note:"Ignore"} };
  assert.deepEqual(checklistLines(state, check), {titles:["Write","Review"],questions:["متى؟","Who？","Why?"]});
});

test("deleting a task unlinks only its own edges and cycles cannot be submitted", () => {
  const rows = ["Draft","Review","Ship"].map((title, i) => ({title,dependsOn:i ? [i-1] : []}));
  rows[0].dependsOn = [2];
  assert.match(planError(rows), /cycle/);
  removeTask(rows, 1);
  assert.deepEqual(rows.map(t => t.dependsOn), [[1],[]]);
  assert.equal(planError(rows), "");
  rows[1].title = "DRAFT";
  assert.match(planError(rows), /different/);
  rows[1].title = "Who?";
  assert.match(planError(rows), /question/);
});

test("only current accepted input offers checklist planning, nested plans unavailable", () => {
  const item = {id:"WNG-1",title:"Parent",status:"backlog"};
  const agent = {id:"A-1",role:"Editor",name:"Builder"};
  const state = { agents:[agent],items:[item],checklists:[{id:"K-1",acceptedAt:"then",input:{item,agent}}] };
  assert.match(String(planPanel(state,item)),/From accepted checklist/);
  state.agents = [{...agent,role:"Updated"}];
  assert.doesNotMatch(String(planPanel(state,item)),/From accepted checklist/);
  assert.equal(String(planPanel(state,{...item,status:"done"})),"");
  state.plans = [{parentID:item.id,tasks:[{itemID:"WNG-2",dependsOn:[]}]}];
  state.items.push({id:"WNG-2",status:"backlog"});
  const child = String(planPanel(state,state.items[1]));
  assert.match(child,/#item\/WNG-1/);
  assert.doesNotMatch(child,/data-plan=/);
});
