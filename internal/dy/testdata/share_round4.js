const assert = require("node:assert/strict");
class Element {
  constructor(tag, text = "") {
    this.tag = tag; this.textContent = text; this.children = [];
  }
  append(...children) {
    for (const child of children) child.parentElement = this;
    this.children.push(...children);
  }
  contains(node) { return node === this || this.children.some(child => child.contains(node)); }
  matches(selector) { return this.tag === "li" && selector.includes("li"); }
  querySelectorAll(selector) {
    return this.children.flatMap(child => [
      ...(selector === "*" || selector.split(", ").includes(child.tag) ? [child] : []),
      ...child.querySelectorAll(selector),
    ]);
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0]; }
  getBoundingClientRect() { return {width: 40, top: this.top || 0}; }
}
const panel = new Element("section");
const suggestions = new Element("aside");
const header = new Element("h2", "分享给朋友");
const list = new Element("div");
panel.append(header, new Element("input"), suggestions, list);
suggestions.scrollHeight = 1000;
suggestions.clientHeight = 100;
const root = {tag: 3, stateNode: {}};
root.stateNode.current = root;
const listFiber = {stateNode: list, return: root, memoizedProps: {}};
root.child = listFiber;
const link = (parent, ...children) => {
  parent.child = children[0];
  children.forEach((child, index) => { child.return = parent; child.sibling = children[index + 1]; });
};
const props = id => ({user: {sec_uid: id}});
const makeRow = (id, avatar, hasButton = true, tag = "li") => {
  const row = new Element(tag);
  row.fiber = {stateNode: row, memoizedProps: props(id)};
  if (avatar) {
    row.img = new Element("img");
    row.img.src = "https://cdn.example/aweme-avatar/" + avatar + "~small.jpeg";
    row.append(row.img);
  }
  if (hasButton) {
    row.button = new Element("button", "分享");
    row.button.__reactFiber$test = {stateNode: row.button, memoizedProps: {}};
    row.button.click = () => assert.fail("clicked a different account");
    row.append(row.button);
    link(row.fiber, row.button.__reactFiber$test);
  }
  return row;
};
const mount = (...rows) => {
  list.children = [];
  list.append(...rows);
  link(listFiber, ...rows.map(row => row.fiber));
};
const icon = {click() {}, dispatchEvent() {}};
let scroll = 0;
list.clientHeight = 100;
let place, missPanel, samples;
const setup = (height, layout) => {
  list.scrollHeight = height;
  samples = 0;
  missPanel = false;
  place = layout;
  list.scrollTop = 0;
};
Object.defineProperty(list, "scrollTop", {get: () => scroll, set: top => {
  scroll = Math.min(list.scrollHeight - list.clientHeight, top);
  place(scroll);
}});
const document = {querySelector: () => icon, querySelectorAll: tag => {
  if (tag !== "*") return [];
  return missPanel && ++samples === 2 ? [] : [header];
}};
const getComputedStyle = node => ({overflowY: node === list || node === suggestions ? "auto" : "visible"});
const window = {fetch() {}};
class XMLHttpRequest {}
class MouseEvent {}
let now = 0; Date.now = () => now; const setTimeout = (callback, delay) => { now += delay; callback(); };

const run = async (name, secUID, avatar, dry) => {
/* SHARE_SCRIPT */
};
(async () => {
  const target = makeRow("selected", "avatar");
  const wrapper = new Element("div");
  wrapper.fiber = {stateNode: wrapper, memoizedProps: props("selected")};
  const bare = makeRow("", "", true, "div");
  const outside = makeRow("", "outside", false).img;
  wrapper.append(outside, bare);
  link(wrapper.fiber, bare.fiber);

  let clicks = 0;
  bare.button.click = target.button.click = () => { clicks++; window.__mdShare = {ok: true, dry: true}; };
  const share = () => run("selected", "selected", "avatar", true);
  setup(100, () => mount(wrapper));
  const boundary = await share();
  const boundaryClicks = clicks;
  console.log("boundary", clicks, boundary.reply ?? boundary.ok);

  clicks = 0;
  const component = {memoizedProps: props("selected")};
  setup(100, () => {
    mount(target);
    target.fiber.memoizedProps = {};
    link(listFiber, component);
    link(component, target.fiber);
  });
  const identity = await share();
  const identityClicks = clicks;
  console.log("component", clicks, identity.reply ?? identity.ok);

  clicks = 0;
  setup(200, top => {
    mount(target);
    target.fiber.memoizedProps = props(top === 50 ? "other" : "selected");
    const avatar = top === 0 ? "avatar" : top === 50 ? "other" : "changed";
    target.img.src = "https://cdn.example/aweme-avatar/" + avatar + "~small.jpeg";
  });
  const reuse = await share();
  const reuseClicks = clicks;
  console.log("reuse", clicks, reuse.reply ?? reuse.ok);

  clicks = 0;
  now = 0;
  list.clientHeight = 20;
  let furthest = 0;
  const rows = [target, ...Array.from({length: 49}, (_, i) => makeRow("friend-" + i, ""))];
  setup(2500, top => {
    furthest = Math.max(furthest, top);
    mount(rows[Math.floor(top / 50)]);
  });
  const budget = await share();
  console.log("budget", clicks, furthest, now, budget.reply ?? budget.ok);

  assert.equal(boundary.ok, undefined);
  assert.equal(boundaryClicks, 0);
  assert.equal(identity.dry, true);
  assert.equal(identityClicks, 1);
  assert.match(reuse.reply, /相同账号/);
  assert.equal(reuseClicks, 0);
  assert.equal(budget.dry, true);
  assert.equal(clicks, 1);
  assert.equal(furthest, 2480);
})().catch(err => { console.error(err); process.exitCode = 1; });
