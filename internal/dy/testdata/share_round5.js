const scenario = process.argv[2];
const target = makeRow("selected", "avatar", true, scenario === "nested" ? "div" : "li");
const placeholder = "https://cdn.example/placeholder.png";
const loaded = target.img.src;
let clicks = 0;
target.button.click = () => { clicks++; window.__mdShare = {ok: true, dry: true}; };

if (scenario === "nested") {
  const actions = new Element("div");
  target.children.pop();
  actions.append(target.button);
  target.append(actions);
  const actionsFiber = {stateNode: actions, memoizedProps: {}};
  link(target.fiber, actionsFiber);
  link(actionsFiber, target.button.__reactFiber$test);
  setup(100, () => mount(target));
} else if (scenario === "scan-avatar") {
  setup(200, top => {
    target.img.src = top === 0 && now === 0 ? placeholder : loaded;
    mount(target);
  });
} else if (scenario === "final-avatar") {
  const other = makeRow("other", "other");
  setup(200, top => {
    target.img.src = now === 0 ? placeholder : loaded;
    mount(top === 0 ? target : other);
  });
} else {
  assert.fail("unknown scenario " + scenario);
}

run("selected", "selected", "avatar", true).then(result => {
  console.log(scenario, clicks, result.reply ?? result.ok);
  assert.equal(clicks, 1);
  assert.equal(result.dry, true);
}).catch(err => { console.error(err); process.exitCode = 1; });
