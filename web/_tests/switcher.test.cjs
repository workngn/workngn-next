const { test } = require("node:test");
const assert = require("node:assert/strict");
const { destinations, matches } = require("../workspace/switcher.js");

const rows = destinations({
  projects: [{id:"P-1", name:"Café"}, {id:"P-2", name:"Notes"}],
  channels: [{id:"C-1", projectID:"P-1", name:"general"}, {id:"C-2", projectID:"P-2", name:"general"}],
  agents: [{id:"A-1", name:"Mira", instructions:"private"}],
  items: [{id:"WNG-2", title:"Order books", projectID:"P-2", description:"private"}],
});
test("switch across projects by channel, ticket number, title or project", () => {
  for (const [query, route] of [["#general cafe", "#channel/C-1"], ["general NOTES","#channel/C-2"],
    ["wng-2","#item/WNG-2"], ["books order","#item/WNG-2"], ["notes tickets","#project/P-2"]]) {
    assert.equal(matches(rows,query)[0].route,route);
  }
  assert.equal(matches(rows,"#general").length,2);
});
test("only destination labels are searchable", () => {
  assert.equal(matches(rows,"inbox")[0].route,"#inbox");
  assert.equal(matches(rows,"agents")[0].route,"#agents");
  assert.equal(matches(rows,"mira")[0].agent,"A-1");
  assert.deepEqual(matches(rows,"private"),[]);
  assert.deepEqual(matches(rows,".*"),[]);
});
