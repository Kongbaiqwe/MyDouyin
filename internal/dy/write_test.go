package dy

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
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
const wrong = makeRow("other", "old-avatar");
const target = makeRow("selected", "new-avatar", true, "div");
const lateAvatar = makeRow("late", "new-avatar");
const lateAccount = makeRow("selected", "other-avatar");
const match = () => recipientRows(list, list.querySelectorAll("button")).filter(({id}) => id === "selected");
mount(wrong, target);
assert.equal(match()[0].button, target.button);
mount(makeRow("selected", "new-avatar", false), makeRow("other", ""));
assert.equal(match().length, 0);
const wrapper = new Element("div");
wrapper.fiber = {stateNode: wrapper, memoizedProps: props("selected")};
const unidentified = makeRow("", "old-avatar");
mount(wrapper);
wrapper.append(unidentified);
link(wrapper.fiber, unidentified.fiber);
assert.equal(match().length, 0, "identity outside the row");

mount(target);
const action = target.button.__reactFiber$test;
const oldRoot = {tag: 3, stateNode: root.stateNode};
const oldRow = {stateNode: target, return: oldRoot, memoizedProps: props("other")};
action.return = oldRow;
assert.equal(match()[0].button, target.button, "committed tree reuses a fiber without an alternate");
const otherAction = {stateNode: target.button, memoizedProps: props("other"), alternate: action};
action.alternate = otherAction;
target.fiber.memoizedProps = {};
link(target.fiber, otherAction);
assert.equal(match().length, 0, "only the committed alternate supplies identity");
const status = new Element("span", "status");
target.append(status);
const rowComponent = {memoizedProps: props("selected")};
const actionWrapper = {memoizedProps: {}};
link(target.fiber, rowComponent);
link(rowComponent, actionWrapper, {stateNode: status});
link(actionWrapper, action);
assert.equal(match()[0].button, target.button, "action wrapper and status are siblings");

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
const setTimeout = callback => callback();
let clicked = 0;
target.button.click = () => { clicked++; window.__mdShare = {ok: true, dry: true}; };
`
	cmd := exec.Command(node, "-")
	cmd.Stdin = strings.NewReader(shareRecipientJS + fixture + `
const run = async (name, secUID, avatar, dry) => {
` + shareJS + `
};
(async () => {
  setup(100, () => mount(wrapper));
  assert.match((await run("selected", "selected", "new-avatar", true)).reply, /无法确认.*身份/);
  assert.equal(clicked, 0);
  setup(200, top => top === 100 ? mount(lateAvatar) : mount(target));
  assert.match((await run("selected", "selected", "new-avatar", true)).reply, /相同头像/);
  assert.equal(clicked, 0);
  setup(200, top => top === 100 ? mount(lateAccount) : mount(target));
  assert.match((await run("selected", "selected", "new-avatar", true)).reply, /相同账号/);
  assert.equal(clicked, 0);

  const longList = [target, ...Array.from({length: 49}, (_, i) => makeRow("friend-" + i, ""))];
  let furthest = 0;
  setup(2500, top => {
    furthest = Math.max(furthest, top);
    target.img.top = top === 0 ? 20 : 33;
    mount(...longList.slice(top <= 50 ? 0 : top / 50, top / 50 + 2));
  });
  missPanel = true;
  assert.equal((await run("selected", "selected", "new-avatar", true)).dry, true);
  assert.equal(furthest, 2400);
  assert.equal(suggestions.scrollTop, undefined, "the search suggestions did not scroll");
  assert.equal(clicked, 1);

  let reachedEnd = false;
  setup(200, top => {
    if (top === 100) reachedEnd = true;
    mount(reachedEnd ? wrong : target);
  });
  assert.match((await run("selected", "selected", "new-avatar", true)).reply, /名单已变更/);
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

func TestVideoFeedbackWrites(t *testing.T) {
	w := &fakeWeb{replies: []string{reply(`{"status_code":0}`)}}
	c := &Client{}
	c.SetWeb(w)
	for _, tc := range []struct {
		path, query, body string
		send              func() error
	}{
		{"commit/dislike/item/", "aweme_id=42&device_platform=webapp", "aweme_id=42", func() error { return c.MarkNotInterested("42") }},
		{"familiar/recommend/submit", "app_name=douyin_web&device_platform=", "is_friend_recommend=0&item_id=42&source=0&type=2", func() error { return c.SetRecommended("42", true) }},
		{"familiar/recommend/cancel", "app_name=douyin_web&device_platform=", "item_id=42&source=0&type=2", func() error { return c.SetRecommended("42", false) }},
	} {
		w.scripts = nil
		if err := tc.send(); err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		if len(w.scripts) != 1 {
			t.Fatalf("%s sent %d requests", tc.path, len(w.scripts))
		}
		args, _ := strings.CutPrefix(w.scripts[0], "const [u, type, body] = ")
		args, _, _ = strings.Cut(args, ";\n")
		var fields [3]string
		if err := json.Unmarshal([]byte(args), &fields); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(fields[0])
		if err != nil {
			t.Fatal(err)
		}
		if u.Path != "/aweme/v1/web/"+tc.path || fields[1] != form || fields[2] != tc.body {
			t.Fatalf("%s sent %q", tc.path, fields)
		}
		want, _ := url.ParseQuery(tc.query)
		for key, value := range want {
			if !u.Query().Has(key) || u.Query().Get(key) != value[0] {
				t.Fatalf("%s query %q missing %s=%q", tc.path, u.RawQuery, key, value[0])
			}
		}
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
			reply(`{"status_code":8}`),
			`{"http":200,"code":0,"follow":1,"text":"{\"status_code\":0,\"follow_status\":1}"}`,
			reply(`{"status_code":0}`),
		},
		cookies: []Cookie{{Name: "sessionid", Value: "s"}},
	}
	c.SetWeb(w)

	st, err := c.SetFollowed("12345", "MS4wLjAB_test", true)
	if err != nil || st != 2 {
		t.Fatalf("follow: st=%d err=%v", st, err)
	}
	st, err = c.SetFollowed("12345", "MS4wLjAB_test", false)
	if err != nil || st != 0 {
		t.Fatalf("unfollow: st=%d err=%v", st, err)
	}
	for i, wantBody := range []string{"type=1&user_id=12345", "type=0&user_id=12345"} {
		line, _, _ := strings.Cut(w.scripts[i], ";\n")
		_, argsJSON, _ := strings.Cut(line, " = ")
		var args []string
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil || len(args) != 3 {
			t.Fatalf("invalid fetch arguments %q: %v", argsJSON, err)
		}
		u, err := url.Parse(args[0])
		if err != nil || u.Host != "www.douyin.com" || u.Path != "/aweme/v1/web/commit/follow/user/" ||
			u.Query().Get("aid") != "6383" || args[1] != form || args[2] != wantBody {
			t.Errorf("follow request: %q, want body %q", args, wantBody)
		}
		if !strings.Contains(w.scripts[i], `method: "POST", credentials: "include"`) {
			t.Fatalf("expected a credentialed POST: %s", w.scripts[i])
		}
	}
	if _, err := c.SetFollowed("12345", "MS4wLjAB_test", true); !errors.Is(err, ErrNeedLogin) {
		t.Fatalf("need login: %v", err)
	}
	for _, label := range []string{"still followed", "missing follow status"} {
		if _, err := c.SetFollowed("12345", "MS4wLjAB_test", false); err == nil {
			t.Errorf("unfollow reported success with %s", label)
		}
	}
	if _, err := c.SetFollowed("", "MS4wLjAB_test", false); err == nil || len(w.scripts) != 5 {
		t.Fatalf("missing UID: err=%v, requests=%d", err, len(w.scripts))
	}
}

// #260: a write Douyin's gateway holds for identity verification answers
// HTTP 200 with nothing and x-tt-verify-passport-decision. It is
// ErrVerifyPassport at once, not tried again, and Resend sends the very
// write again, until Douyin takes it.
func TestWriteHeldForPassportVerification(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("HOME", configDir)
	t.Setenv("APPDATA", configDir)
	t.Setenv("XDG_CONFIG_HOME", configDir)
	held, _ := json.Marshal(map[string]any{"http": 200, "code": nil, "text": "",
		"passport": `{"account_flow":"verify","event_params":{"verify_reason":"gateway_biz_verify","verify_scene":"/aweme/v1/web/commit/item/digg/"},"verify_way_name_list":"mobile_sms_verify,qr_code_verify"}`})
	w := &fakeWeb{replies: []string{string(held)}, cookies: []Cookie{{Name: "sessionid", Value: "s"}}}
	c := &Client{}
	c.SetWeb(w)
	err := c.SetLiked("7", true)
	var pe *PassportError
	if !errors.Is(err, ErrVerifyPassport) || !errors.As(err, &pe) || pe.Scene != "/aweme/v1/web/commit/item/digg/" {
		t.Fatalf("held like: %v", err)
	}
	if len(w.scripts) != 1 || !strings.Contains(w.scripts[0], `r.headers.get("x-tt-verify-passport-decision")`) {
		t.Fatalf("held like asked %d times", len(w.scripts))
	}
	// Still held: the same write goes, and is held again.
	if _, err := pe.Resend(context.Background()); !errors.Is(err, ErrVerifyPassport) || w.scripts[1] != w.scripts[0] {
		t.Fatalf("resend while held: %v", err)
	}
	w.replies = []string{reply(`{"status_code":0,"is_digg":0}`)}
	b, err := pe.Resend(context.Background())
	if err != nil || !strings.Contains(string(b), `"status_code":0`) || w.scripts[2] != w.scripts[0] {
		t.Fatalf("resend once passed: %q %v", b, err)
	}
	if got := c.cookies().cookie; got != "sessionid=s" {
		t.Fatalf("cookies after the resend: %q", got)
	}

	// Another account_flow, or none, is no verification: tried again as before.
	other, _ := json.Marshal(map[string]any{"http": 200, "code": nil, "text": "", "passport": `{"account_flow":"login"}`})
	w.replies, w.scripts = []string{string(other)}, nil
	if err := c.SetSaved("7", 0, true); errors.Is(err, ErrVerifyPassport) || len(w.scripts) != 3 {
		t.Fatalf("other flow: %v after %d tries", err, len(w.scripts))
	}

	// A follow held so lands with its follow_status once resent.
	w.replies, w.scripts = []string{string(held), `{"http":200,"code":0,"text":"{\"status_code\":0,\"follow_status\":2}"}`}, nil
	if _, err := c.SetFollowed("1", "", true); !errors.As(err, &pe) {
		t.Fatalf("held follow: %v", err)
	}
	b, err = pe.Resend(context.Background())
	if st, ferr := FollowStatus(b, true); err != nil || ferr != nil || st != 2 {
		t.Fatalf("follow resent: st=%d %v %v", st, err, ferr)
	}
}
