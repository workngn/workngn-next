const test = require("node:test");
const assert = require("node:assert/strict");
const { newMessages, readBar } = require("../workspace/channel-read.js");

function sample() {
  return {
    messages:[
      {id:"M-1",channelID:"C-1"}, {id:"M-2",channelID:"C-2"},
      {id:"M-3",channelID:"C-1"}, {id:"M-4",channelID:"C-1",parentID:"M-1"},
      {id:"M-5",channelID:"C-1",parentID:"M-3"},
    ],
    readThrough:{"C-1":"M-1","C-2":"M-2"},
  };
}

test("read navigation follows append order and jumps into the correct thread", () => {
  const state=sample(), channel={id:"C-1"};
  assert.deepEqual([...newMessages(state)], [["C-1",state.messages.slice(2)]]);
  const bar=String(readBar(state,channel));
  assert.match(bar,/3 new · 2 replies/);
  assert.match(bar,/#channel\/C-1\/M-3\/new/);
  assert.match(bar,/#thread\/M-1\/M-4\/new/);
  assert.match(bar,/data-through="M-5"/);
  assert.match(String(readBar(state,channel,state.messages[3])),/#thread\/M-3\/M-5\/new/);
  assert.equal(readBar(state,{id:"C-2"}),"");
  state.reviewAvailable=true;
  assert.equal(readBar(state,channel),"");
});
