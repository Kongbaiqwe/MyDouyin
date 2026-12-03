package dy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestShareRecipientUsesAccountID(t *testing.T) {
	selected := User{ID: "selected", Avatar: "https://cdn.example/aweme-avatar/old-avatar~small.jpeg"}
	updated := User{ID: selected.ID, Avatar: "https://cdn.example/aweme-avatar/new-avatar~small.jpeg"}
	other := User{ID: "other", Avatar: selected.Avatar}
	if key, err := shareRecipientAvatar([]User{updated, other}, selected.ID); err != nil || key != "new-avatar" {
		t.Fatalf("refreshed recipient avatar = %q, %v", key, err)
	}
	other.Avatar = updated.Avatar
	if _, err := shareRecipientAvatar([]User{updated, other}, selected.ID); err == nil {
		t.Fatal("preflight accepted a shared avatar")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is required to execute the share panel JavaScript fixture")
	}
	const fixture = `
const assert = require("node:assert/strict");
class Element {
  constructor(parent, text) { this.parent = parent; this.text = text; }
  contains(node) { return node === this || !!node.parent && this.contains(node.parent); }
}
const panel = new Element();
const list = new Element(panel);
const root = { tag: 3, stateNode: {} };
root.stateNode.current = root;
const listFiber = { stateNode: list, return: root, memoizedProps: {} };
const makeRow = (id, name, avatar, hasButton = true) => {
  const row = new Element(list);
  row.name = name;
  row.avatar = avatar;
  row.fiber = { stateNode: row, return: listFiber, memoizedProps: {user: {sec_uid: id}} };
  if (hasButton) {
    row.button = new Element(row, "分享");
    row.button.__reactFiber$test = { stateNode: row.button, return: row.fiber, memoizedProps: {} };
  }
  return row;
};
const leaves = (panel, text) => rows.flatMap(row => row.button?.text === text ? [row.button] : []);
const wrong = makeRow("other", "当前昵称", "old-avatar");
const target = makeRow("selected", "旧昵称", "new-avatar");
const match = () => recipientButton(panel, list, "selected");
let rows = [wrong, target];
assert.equal(match(), target.button);
assert.equal(recipientButton(panel, list, ""), "not listed");
rows = [wrong];
assert.equal(match(), "not listed");
rows = [makeRow("selected", "甲", "new-avatar", false), makeRow("other", "乙", "svg")];
assert.equal(match(), "not listed");
rows = [target];
assert.equal(match(), target.button);
rows.push(makeRow("late", "迟挂载", "new-avatar"));
assert.equal(match(), target.button);
rows.push(makeRow("selected", "重复账号", "new-avatar"));
assert.equal(match(), "ambiguous");
rows = [target];
listFiber.memoizedProps = {user: {sec_uid: "selected"}};
target.fiber.memoizedProps = {};
assert.equal(match(), "not listed");
const stale = target.button.__reactFiber$test;
stale.return = {memoizedProps: {user: {sec_uid: "selected"}}, return: {tag: 3, stateNode: root.stateNode}};
stale.alternate = {stateNode: target.button, return: wrong.fiber, memoizedProps: {}};
assert.equal(match(), "not listed");
const header = new Element(panel, "分享给朋友");
header.parentElement = panel;
const icon = {click() {}, dispatchEvent() {}};
const image = (top) => ({src: "https://cdn.example/aweme-avatar/new-avatar~small.jpeg",
  getBoundingClientRect: () => ({width: 40, top: top - list.scrollTop})});
const late = makeRow("late", "迟挂载", "new-avatar");
for (const button of [header, target.button, late.button]) {
  button.children = [];
  button.textContent = button.text;
  button.getBoundingClientRect = () => ({width: 40});
  button.querySelector = () => null;
}
const targetAction = target.button.__reactFiber$test;
targetAction.return = target.fiber;
target.fiber.memoizedProps = {user: {sec_uid: "selected"}};
let scroll = 0;
Object.defineProperty(list, "scrollTop", {get: () => scroll, set: top => {scroll = Math.min(100, top);}});
list.scrollHeight = 200;
list.clientHeight = 100;
list.children = [{}];
list.getBoundingClientRect = () => ({top: 0});
let mountDuplicate = true;
list.querySelectorAll = tag => tag === "img" ? (scroll === 100 && mountDuplicate ? [image(120)] : [image(20)]) : [];
panel.querySelector = tag => tag === "input" ? {} : null;
panel.querySelectorAll = () => scroll === 100 && mountDuplicate ? [list, late.button] : [list, target.button];
const document = {querySelector: () => icon, querySelectorAll: tag => tag === "*" ? [header] : []};
const getComputedStyle = node => ({overflowY: node === list ? "auto" : "visible"});
const window = {fetch() {}};
class XMLHttpRequest {}
class MouseEvent {}
const setTimeout = callback => callback();
let clicked = 0;
target.button.click = () => { clicked++; window.__mdShare = {ok: true, dry: true}; };
late.button.click = () => assert.fail("clicked a different account");
`
	cmd := exec.Command(node, "-")
	cmd.Stdin = strings.NewReader(shareRecipientJS + fixture + `
const run = async (name, secUID, avatar, dry) => {
` + shareJS + `
};
(async () => {
  assert.match((await run("selected", "selected", "new-avatar", true)).reply, /相同头像/);
  assert.equal(clicked, 0);
  mountDuplicate = false;
  assert.equal((await run("selected", "selected", "new-avatar", true)).dry, true);
  assert.equal(clicked, 1);
})().catch(err => { console.error(err); process.exitCode = 1; });
`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("share recipient fixture: %v\n%s", err, out)
	}
}

// fakeWeb answers each Eval with the next of replies, and keeps the scripts.
type fakeWeb struct {
	replies []string
	scripts []string
	cookies []Cookie
}

func (w *fakeWeb) Eval(_ context.Context, js string) ([]byte, error) {
	w.scripts = append(w.scripts, js)
	r := w.replies[0]
	if len(w.replies) > 1 {
		w.replies = w.replies[1:]
	}
	return []byte(r), nil
}

func (w *fakeWeb) Load(context.Context, string, bool) error { return nil }
func (w *fakeWeb) Cookies() ([]Cookie, error)               { return w.cookies, nil }

// reply is what the page reports of an answer of Douyin's, text.
func reply(text string) string {
	var top struct {
		Code *int `json:"status_code"`
	}
	json.Unmarshal([]byte(text), &top)
	b, _ := json.Marshal(map[string]any{"http": 200, "code": top.Code, "text": text})
	return string(b)
}

// A write goes through the page, once it signs; the page's renewed cookies
// become the client's. Douyin's 用户未登录 is not tried again.
func TestWriteThroughWeb(t *testing.T) {
	usePersistentTestConfig(t)
	c := &Client{}
	if err := c.SetLiked("1", true); !errors.Is(err, errNoWeb) {
		t.Fatalf("without a page: %v", err)
	}
	// A refusal nesting a status of 0 is a refusal.
	w := &fakeWeb{replies: []string{reply(`{"status_code":2154,"user_collect_count":{"status_code":0}}`), reply(`{"status_code":0,"is_digg":0}`)},
		cookies: []Cookie{{Name: "sessionid", Value: "s"}, {Name: "ttwid", Value: "t"}}}
	c.SetWeb(w)
	if err := c.SetLiked("7", true); err != nil {
		t.Fatal(err)
	}
	if len(w.scripts) != 2 || !strings.Contains(w.scripts[0], "/aweme/v1/web/commit/item/digg/") || !strings.Contains(w.scripts[0], `"aweme_id=7\u0026item_type=0\u0026type=1"`) {
		t.Fatalf("scripts: %q", w.scripts)
	}
	if got := c.cookies().cookie; got != "sessionid=s; ttwid=t" {
		t.Fatalf("cookies after: %q", got)
	}
	w.replies, w.scripts = []string{reply(`{"status_code":8,"status_msg":"用户未登录"}`)}, nil
	if err := c.SetSaved("7", 0, true); !errors.Is(err, ErrNeedLogin) || len(w.scripts) != 1 {
		t.Fatalf("logged out: %v after %d tries", err, len(w.scripts))
	}
}

type blockingWeb struct {
	mu      sync.Mutex
	order   []string
	started chan string
	release chan struct{}
}

func (w *blockingWeb) Eval(_ context.Context, js string) ([]byte, error) {
	kind := "other"
	switch {
	case strings.Contains(js, "history/write"):
		kind = "history"
	case strings.Contains(js, "aweme/stats"):
		kind = "stats"
	case strings.Contains(js, "commit/item/digg"):
		kind = "like"
	}
	w.mu.Lock()
	w.order = append(w.order, kind)
	w.mu.Unlock()
	if kind == "history" && w.started != nil {
		select {
		case w.started <- kind:
		default:
		}
		<-w.release
	}
	return []byte(reply(`{"status_code":0}`)), nil
}

func (w *blockingWeb) Load(context.Context, string, bool) error { return nil }
func (w *blockingWeb) Cookies() ([]Cookie, error)               { return nil, nil }

func TestInteractiveWritePreemptsWatched(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	w := &blockingWeb{started: make(chan string, 1), release: make(chan struct{})}
	c := &Client{}
	c.SetWeb(w)

	done := make(chan error, 2)
	go func() { done <- c.Watched("v1", "u1", 0) }()
	<-w.started // history/write holds the gate; aweme/stats will wait behind interactive writes

	// Queue an interactive like while history/write is still in flight.
	go func() { done <- c.SetLiked("v2", true) }()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		writeGate.mu.Lock()
		waiting := writeGate.interactive
		writeGate.mu.Unlock()
		if waiting > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	close(w.release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.order) != 3 || w.order[0] != "history" || w.order[1] != "like" || w.order[2] != "stats" {
		t.Fatalf("interactive write did not preempt watched: order=%v", w.order)
	}
}

func TestSaveCookiesSkipsUnchangedWrite(t *testing.T) {
	usePersistentTestConfig(t)
	c := &Client{}
	cs := []Cookie{{Name: "sessionid", Value: "abc"}, {Name: "ttwid", Value: "xyz"}}
	if err := c.SaveCookies(cs); err != nil {
		t.Fatal(err)
	}
	file, err := cookieFile()
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(file, past, past); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveCookies(cs); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.ModTime().After(past.Add(time.Second)) {
		t.Fatalf("unchanged cookies rewrote %s", file)
	}
}

func TestSetFollowedThroughWeb(t *testing.T) {
	usePersistentTestConfig(t)
	c := &Client{}
	w := &fakeWeb{
		replies: []string{
			`{"http":200,"code":0,"follow":2,"text":"{\"status_code\":0,\"follow_status\":2}"}`,
			`{"http":200,"code":0,"follow":0,"text":"{\"status_code\":0,\"follow_status\":0}"}`,
			`{"http":200,"code":8,"follow":null,"text":"{\"status_code\":8}"}`,
		},
		cookies: []Cookie{{Name: "sessionid", Value: "s"}},
	}
	c.SetWeb(w)

	st, err := c.SetFollowed("12345", "MS4wLjAB_test", true)
	if err != nil || st != 2 {
		t.Fatalf("follow: st=%d err=%v", st, err)
	}
	if !strings.Contains(w.scripts[0], "/aweme/v1/web/commit/follow/user/") ||
		!strings.Contains(w.scripts[0], "user_id=12345") ||
		!strings.Contains(w.scripts[0], "sec_user_id=MS4wLjAB_test") ||
		!strings.Contains(w.scripts[0], "type=1") {
		t.Fatalf("follow script: %s", w.scripts[0])
	}

	st, err = c.SetFollowed("12345", "MS4wLjAB_test", false)
	if err != nil || st != 0 || !strings.Contains(w.scripts[1], "type=0") {
		t.Fatalf("unfollow: st=%d err=%v script=%s", st, err, w.scripts[1])
	}

	if _, err := c.SetFollowed("12345", "MS4wLjAB_test", true); !errors.Is(err, ErrNeedLogin) {
		t.Fatalf("need login: %v", err)
	}
}
