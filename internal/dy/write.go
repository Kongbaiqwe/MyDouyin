package dy

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Writes (likes, saves, 稍后再看, bullet comments, shares) go through Web,
// a Douyin page of the app's own, logged in there by the user's scan: its
// scripts add what a write needs, the signature, the ticket guard's headers
// and x-tt-session-dtrait, which binds the session to the device it was
// made on. Never send a write from Go with the session's cookies: Douyin
// answers 用户未登录 and logs the session out everywhere (2026-11-16, a
// login was lost so). Nor touch the page's natives before a write: with
// Headers.prototype and XMLHttpRequest.prototype hooked to read what the
// SDK adds, the page's own fetch got 403 and the session died with it
// (2026-11-16 20:54, a second login lost).
type Web interface {
	// Eval runs js, the body of an async function, in the page once its
	// scripts are up, and returns the JSON of what it returns.
	Eval(ctx context.Context, js string) ([]byte, error)
	// Load goes to url, and lays the page out, hidden under the app, while
	// layout: what a script finds by its place needs it.
	Load(ctx context.Context, url string, layout bool) error
	// Cookies are the page's douyin.com cookies.
	Cookies() ([]Cookie, error)
}

// Cookie is a cookie as cookies.json keeps it.
type Cookie struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
	Expires  int64  `json:"expires"`
	Secure   bool   `json:"secure"`
	HTTPOnly bool   `json:"httpOnly"`
}

// LoggedIn tells whether cookies hold a login.
func LoggedIn(cs []Cookie) bool {
	for _, ck := range cs {
		if ck.Name == "sessionid" && ck.Value != "" {
			return true
		}
	}
	return false
}

// SetWeb gives the client the page its writes go through.
func (c *Client) SetWeb(w Web) { c.web = w }

// SaveCookies keeps cs as the client's login, in cookies.json too.
func (c *Client) SaveCookies(cs []Cookie) error {
	b, _ := json.Marshal(cs)
	c.cookieSaveMu.Lock()
	defer c.cookieSaveMu.Unlock()
	if bytes.Equal(b, c.savedCookies) && c.login.Load() != nil {
		return nil
	}
	file, err := cookieFile()
	if err != nil {
		return err
	}
	if err := writePrivate(file, b); err != nil {
		return err
	}
	c.savedCookies = b
	l := loginFromCookies(cs)
	c.login.Store(&l)
	c.needAnon.Store(false)
	return nil
}

// Logout forgets the login, its cookies and ticket guard material; the
// client goes on anonymous.
func (c *Client) Logout() error {
	c.cookieSaveMu.Lock()
	c.savedCookies = nil
	c.cookieSaveMu.Unlock()
	for _, f := range []func() (string, error){cookieFile, guardFile} {
		if p, err := f(); err == nil {
			if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	c.login.Store(nil)
	if !c.loadCachedDevice() {
		c.needAnon.Store(true)
	}
	return nil
}

// writePrivate writes a file only the user reads, whole or not at all.
func writePrivate(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// writeGate serializes page-backed requests while giving interactive user actions
// (like, collect, comment like, reply expansion) priority over background
// watch-history flushes so a batch never blocks a click.
var writeGate = func() *pageGate {
	g := &pageGate{}
	g.cond = sync.NewCond(&g.mu)
	return g
}()

type pageGate struct {
	mu          sync.Mutex
	cond        *sync.Cond
	busy        bool
	interactive int
}

func (g *pageGate) lock(interactive bool) {
	g.mu.Lock()
	if interactive {
		g.interactive++
		for g.busy {
			g.cond.Wait()
		}
		g.interactive--
	} else {
		for g.busy || g.interactive > 0 {
			g.cond.Wait()
		}
	}
	g.busy = true
	g.mu.Unlock()
}

func (g *pageGate) unlock() {
	g.mu.Lock()
	g.busy = false
	g.cond.Broadcast()
	g.mu.Unlock()
}

var (
	errNoWeb = errors.New("要先扫码登录抖音")
	// ErrNeedLogin is a write Douyin refused for want of a login.
	ErrNeedLogin = errors.New("抖音说没登录，请重新扫码登录")
	// ErrVerifyPassport is a write Douyin's gateway held for the account's
	// identity verification (短信 or 扫码): HTTP 200, an empty body, and
	// x-tt-verify-passport-decision with account_flow "verify" (#260).
	// Retrying from the hidden page only meets it again: the user has to
	// pass it in a page they see.
	ErrVerifyPassport = errors.New("抖音要求先完成身份验证（短信或扫码）")
)

// PassportError is ErrVerifyPassport with the write it held, which Resend
// sends again once the verification is up in a page the user sees.
type PassportError struct {
	Scene string // the endpoint Douyin verifies for, as its decision names it
	c     *Client
	js    string
}

func (e *PassportError) Error() string        { return ErrVerifyPassport.Error() }
func (e *PassportError) Is(target error) bool { return target == ErrVerifyPassport }

// Resend sends the held write once more from the page, as it is now, and
// returns Douyin's answer when it took it. It does not wait for writeGate:
// it runs while the verification panel holds the page, and Douyin's SDK
// may keep the fetch pending until the user is through, as long as ctx.
func (e *PassportError) Resend(ctx context.Context) ([]byte, error) {
	if e.c.web == nil {
		return nil, errNoWeb
	}
	b, err := e.c.web.Eval(ctx, e.js)
	if err != nil {
		return nil, err
	}
	r, err := parseWriteReply(b)
	if err != nil {
		return nil, err
	}
	text, err := r.outcome()
	switch pe, _ := err.(*PassportError); {
	case err == nil:
		e.c.syncCookies()
	case pe != nil:
		pe.c, pe.js = e.c, e.js
	case err == errRetry:
		err = fmt.Errorf("抖音没接受（HTTP %d）：%.200s", r.HTTP, r.Text)
	}
	return text, err
}

// writeReply is what the page reports of a write's answer: only the
// reply's own status_code counts, it may nest others, as
// user_collect_count's.
type writeReply struct {
	HTTP     int
	Code     *int
	Text     string
	Passport string // x-tt-verify-passport-decision, when Douyin sent one
}

func parseWriteReply(b []byte) (writeReply, error) {
	var r writeReply
	err := json.Unmarshal(b, &r)
	return r, err
}

// outcome is the reply's text when Douyin took the write, or why not;
// errRetry for an answer worth trying again.
func (r writeReply) outcome() ([]byte, error) {
	switch {
	case r.HTTP == 200 && r.Code != nil && *r.Code == 0:
		return []byte(r.Text), nil
	case r.Code != nil && *r.Code == 8:
		return nil, ErrNeedLogin
	}
	var d struct {
		Flow  string `json:"account_flow"`
		Event struct {
			Scene string `json:"verify_scene"`
		} `json:"event_params"`
	}
	if r.Passport != "" && json.Unmarshal([]byte(r.Passport), &d) == nil && d.Flow == "verify" {
		return nil, &PassportError{Scene: d.Event.Scene}
	}
	return nil, errRetry
}

var errRetry = errors.New("retry")

const (
	form      = "application/x-www-form-urlencoded; charset=UTF-8"
	writeHost = "https://www-hj.douyin.com"
)

// write sends a form to a write endpoint.
func (c *Client) write(path, body string) error {
	return c.post(path, "", body, form)
}

// post sends a POST to a write endpoint, with query and a body of type,
// from the page, and saves the cookies it leaves renewed.
func (c *Client) post(path, query, body, typ string) error {
	return c.send(path, query, body, typ, 3)
}

// send is post, tried up to tries times, with interactive priority and cookie sync.
func (c *Client) send(path, query, body, typ string, tries int) error {
	return c.sendOpt(path, query, body, typ, tries, true, true)
}

func (c *Client) sendOpt(path, query, body, typ string, tries int, interactive, syncCookie bool) error {
	_, err := c.sendResult(writeHost+path, query, body, typ, tries, interactive, syncCookie)
	return err
}

func (c *Client) sendResult(endpoint, query, body, typ string, tries int, interactive, syncCookie bool) ([]byte, error) {
	writeGate.lock(interactive)
	defer writeGate.unlock()
	if c.web == nil {
		return nil, errNoWeb
	}
	params, err := url.ParseQuery(query)
	if err != nil {
		return nil, err
	}
	base := "aid=6383&channel=channel_pc_web&pc_client_type=1&version_code=170400&version_name=17.4.0"
	if !params.Has("device_platform") {
		base = "device_platform=webapp&" + base
	}
	u := endpoint + "?" + base
	if query != "" {
		u += "&" + query
	}
	args, _ := json.Marshal([]string{u, typ, body})
	// Douyin exposes x-tt-verify-passport-decision to the page across
	// origins (#260's log read it so).
	js := "const [u, type, body] = " + string(args) + `;
const r = await fetch(u, { method: "POST", credentials: "include", headers: { "content-type": type }, body });
const t = await r.text();
let code = null;
try { code = JSON.parse(t).status_code; } catch {}
return { http: r.status, code, text: code === 0 ? t : t.slice(0, 300), passport: r.headers.get("x-tt-verify-passport-decision") || "" };`
	var r writeReply
	for try := range tries {
		if try > 0 {
			time.Sleep(time.Second) // a page just loaded may sign only once its scripts settle
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		var b []byte
		b, err = c.web.Eval(ctx, js)
		cancel()
		if err == nil {
			r, err = parseWriteReply(b)
		}
		if err != nil {
			continue
		}
		text, out := r.outcome()
		switch pe, _ := out.(*PassportError); {
		case out == nil:
			if syncCookie {
				c.syncCookies()
			}
			return text, nil
		case pe != nil:
			pe.c, pe.js = c, js
			return nil, pe
		case out != errRetry:
			return nil, out
		}
	}
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("抖音没接受（HTTP %d）：%.200s", r.HTTP, r.Text)
}

// pageGet reads path with query from the page, whose scripts sign it as
// theirs: a read Douyin holds back from the client for its verification
// (ErrVerify) it gives the page once the page has passed it (2026-11-19,
// replies: passed in the page, the client's next ask was held back again).
// Because pageGet runs in the hidden WebView, verifyCenter can intercept fetch
// and mount an invisible captcha modal that holds fetch pending; polling for
// captcha DOM changes and bounding the wait returns ErrVerify promptly instead
// of stalling writeGate for 30s. Douyin's pages always hold a hidden
// iframe#nocaptcha-container (src …/rc-verifycenter/rmc-nocaptcha/…), which is
// no captcha: only the captcha's own iframe (…/verifycenter/captcha/v2) or its
// frameless wrapper counts (2026-11-24, measured on www.douyin.com and signPage).
func (c *Client) pageGet(path, query string) ([]byte, error) {
	writeGate.lock(true)
	defer writeGate.unlock()
	if c.web == nil {
		return nil, ErrVerify
	}
	args, _ := json.Marshal("https://www.douyin.com" + pagePath(path, query))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := c.web.Eval(ctx, "const url = "+string(args)+`;
const capEl = document.getElementById("captcha_container");
const capBefore = capEl ? capEl.childElementCount : 0;
const bodyBefore = document.body ? document.body.childElementCount : 0;
const hasCaptcha = () => {
  if (capEl && capEl.childElementCount > capBefore) return true;
  if (window.__mdSignPage && document.body && document.body.childElementCount > bodyBefore) {
    for (let i = bodyBefore; i < document.body.children.length; i++) {
      const tag = document.body.children[i].tagName;
      if (tag !== "SCRIPT" && tag !== "STYLE" && tag !== "LINK") return true;
    }
  }
  if (document.querySelector(".captcha_verify_container, .vc-captcha-verify-container, #secsdk-captcha-drag-wrapper, iframe[src*='/verifycenter/captcha/'], #vc_captcha_wrapper")) return true;
  return [...document.querySelectorAll("#uc-second-verify *, .second-verify-mask, [class*='second_verify_mask'], [class*='face_auth_mask'], .vc-second-valid-container, .vc-second-valid-mask")].some(el => {
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility === "visible";
  });
};
return await new Promise((resolve, reject) => {
  let done = false;
  const finish = (v) => {
    if (done) return;
    done = true;
    clearInterval(iv);
    clearTimeout(to);
    resolve(v);
  };
  const iv = setInterval(() => {
    if (hasCaptcha()) finish({ http: 200, text: "", verify: true });
  }, 200);
  const to = setTimeout(() => finish({ http: 200, text: "", verify: true }), 10000);
  fetch(url, { credentials: "include" }).then(async (r) => {
    const text = await r.text();
    finish({ http: r.status, text });
  }).catch((e) => {
    if (!done) {
      done = true;
      clearInterval(iv);
      clearTimeout(to);
      reject(e);
    }
  });
});`)
	if err != nil {
		return nil, err
	}
	var r struct {
		HTTP   int
		Text   string
		Verify bool
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	switch {
	case r.Verify:
		return nil, ErrVerify // hidden page mounted or stalled on verification captcha
	case r.HTTP != 200:
		return nil, fmt.Errorf("dy: %s HTTP %d", path, r.HTTP)
	case r.Text == "":
		return nil, ErrVerify // the page is held back too: it has to pass first
	}
	c.syncCookies()
	return []byte(r.Text), nil
}

// pagePath is path with query as the page asks it.
func pagePath(path, query string) string {
	return path + "?device_platform=webapp&aid=6383&channel=channel_pc_web&" + query
}

// SyncCookies saves the page's current douyin.com cookies when they hold a login.
func (c *Client) SyncCookies() {
	if c.web != nil {
		c.syncCookies()
	}
}

// syncCookies saves the page's cookies, which it renews as it goes, while
// they hold the login.
func (c *Client) syncCookies() {
	if cs, err := c.web.Cookies(); err == nil && LoggedIn(cs) {
		c.SaveCookies(cs)
	}
}

// RefreshGuard saves the ticket guard's material (guard.go), which the page
// keeps in its localStorage.
func (c *Client) RefreshGuard() error {
	writeGate.lock(true)
	defer writeGate.unlock()
	if c.web == nil {
		return errNoWeb
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, err := c.web.Eval(ctx, `const j = (k) => JSON.parse(localStorage.getItem(k) || "null");
const cr = j("security-sdk/s_sdk_crypt_sdk"), s = j("security-sdk/s_sdk_sign_data_key/web_protect"), v = j("security-sdk/s_sdk_server_cert_key");
if (!cr || !s || !v) return null;
const cd = JSON.parse(cr.data), sd = JSON.parse(s.data);
return { ticket: sd.ticket, ts_sign: sd.ts_sign, private_key: cd.ec_privateKey, server_cert: v.cert };`)
	if err != nil {
		return err
	}
	var g guard
	if err := json.Unmarshal(b, &g); err != nil || g.Ticket == "" || g.PrivateKey == "" || g.ServerCert == "" {
		return errors.New("抖音页面里没有签名素材，可能没登录")
	}
	file, err := guardFile()
	if err != nil {
		return err
	}
	return writePrivate(file, b)
}

// SetLiked likes the video with the given ID, or takes the like back.
func (c *Client) SetLiked(id string, on bool) error {
	return c.write("/aweme/v1/web/commit/item/digg/", fmt.Sprintf("aweme_id=%s&item_type=0&type=%d", id, b2i(on)))
}

func (c *Client) MarkNotInterested(id string) error {
	item := url.Values{"aweme_id": {id}}.Encode()
	return c.sendOpt("/aweme/v1/web/commit/dislike/item/", item, item, form, 1, true, true)
}

func (c *Client) SetRecommended(id string, on bool) error {
	path := "/aweme/v1/web/familiar/recommend/cancel"
	body := url.Values{"item_id": {id}, "type": {"2"}, "source": {"0"}}
	if on {
		path = "/aweme/v1/web/familiar/recommend/submit"
		body.Set("is_friend_recommend", "0")
	}
	return c.post(path, "app_name=douyin_web&device_platform=", body.Encode(), form)
}

// SetSaved saves the item with the given ID (收藏), or takes it out;
// awemeType is its Video.AwemeType, 68 for a 图文 post.
func (c *Client) SetSaved(id string, awemeType int, on bool) error {
	return c.write("/aweme/v1/web/aweme/collect/", fmt.Sprintf("action=%d&aweme_id=%s&aweme_type=%d", b2i(on), id, awemeType))
}

// SetFollowed follows or unfollows a user (type 1 follows, 0 unfollows) through
// the logged-in WebView page and returns the resulting follow_status (0, 1, or 2).
func (c *Client) SetFollowed(uid, _ string, on bool) (int, error) {
	if uid == "" {
		return 0, errors.New("缺少作者 UID")
	}
	body := url.Values{"user_id": {uid}, "type": {strconv.Itoa(b2i(on))}}
	b, err := c.sendResult("https://www.douyin.com/aweme/v1/web/commit/follow/user/", "", body.Encode(), form, 3, true, true)
	if err != nil {
		return 0, err
	}
	return FollowStatus(b, on)
}

// FollowStatus is the follow_status Douyin's answer to commit/follow/user
// gives, checked against on, what was asked.
func FollowStatus(b []byte, on bool) (int, error) {
	var r struct {
		Follow *int `json:"follow_status"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return 0, err
	}
	if r.Follow == nil || *r.Follow < 0 || *r.Follow > 2 {
		return 0, errors.New("抖音未返回有效的关注状态")
	}
	if (*r.Follow != 0) != on {
		return 0, errors.New("抖音未更新关注状态")
	}
	return *r.Follow, nil
}

// SetCommentLiked likes a comment (cid) of the video with the given ID, or
// takes the like back, as the page's heart does: digg_type 1 likes, 2 takes
// back; level 1 is a comment, 3 a reply (read from Douyin's page, 2026-11-16).
func (c *Client) SetCommentLiked(videoID, cid string, reply, on bool) error {
	digg, level := "2", "1"
	if on {
		digg = "1"
	}
	if reply {
		level = "3"
	}
	q := url.Values{"cid": {cid}, "aweme_id": {videoID}, "digg_type": {digg}, "channel_id": {"0"}, "app_name": {"aweme"},
		"item_type": {"0"}, "level": {level}, "enter_from": {"video_detail"}, "previous_page": {"video_detail"}}
	return c.post("/aweme/v1/web/comment/digg", q.Encode(), "", form)
}

// Watched tells Douyin the user watched the video with the given ID, as its
// page does as one plays: into 观看历史, and a play counted. Without it the
// recommend feed brings back what was watched here (2026-11-19).
// authorUID is the author's numeric ID (Video.AuthorUID), awemeType its
// Video.AwemeType.
func (c *Client) Watched(id, authorUID string, awemeType int) error {
	q := url.Values{"author_id": {authorUID}, "aweme_id": {id}}
	if err := c.sendOpt("/aweme/v1/web/history/write/", "", q.Encode(), form, 3, false, false); err != nil {
		return err
	}
	// Best effort, once: Douyin answers most videos' play with nothing, its
	// own page's too (2026-11-19, 3 of 4 from www.douyin.com, fetch and XHR).
	q = url.Values{"aweme_type": {strconv.Itoa(awemeType)}, "item_id": {id}, "play_delta": {"1"}, "source": {"0"}}
	c.sendOpt("/aweme/v2/web/aweme/stats/", "", q.Encode(), form, 1, false, false)
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SetWatchLater puts the video with the given ID in 稍后再看, or takes it out.
func (c *Client) SetWatchLater(id string, on bool) error {
	if on {
		body, _ := json.Marshal(map[string]any{"item_to_playinfo": map[string]any{id: map[string]int{"play_duration": 0, "loop_status": 0}}, "action_type": 1})
		return c.post("/aweme/v1/web/watchlater/upsert/", "", string(body), "application/json")
	}
	body, _ := json.Marshal(map[string]any{"remove_item_ids": []string{id}, "remove_type": 0})
	return c.post("/aweme/v1/web/watchlater/remove/", "", string(body), "application/json")
}

// SendDanmaku posts a bullet comment on the video with the given ID, at
// where it plays; everyone watching it sees it. uid is the user's own
// numeric ID (User.UID).
func (c *Client) SendDanmaku(id, uid string, at time.Duration, text string) error {
	q := url.Values{"item_id": {id}, "offset_time": {fmt.Sprint(at.Milliseconds())}, "text": {text}, "user_id": {uid},
		"enter_from": {"video_detail"}, "previous_page": {"video_detail"}}
	return c.post("/aweme/v1/web/danmaku/post_v2/", q.Encode(), "", form)
}

type Sharee struct {
	ID           string // the account's sec_uid, or the group's conversation short ID
	Name, Avatar string
	Group        bool
}

// ShareFriends lists the accounts and group chats the web page's share panel
// offers, in its order, for the panel shares to no one it does not list
// (#53). The page asks im/spotlight/relation as below and lists, leaving out
// whom remove_share_panel_info names, those shared to lately, then
// sorted_info's, then the followings, mutual ones first (its ShareContent
// chunk, 2026-12-04). Without source=coldup and the time now the recent ones
// never came, and the list was only whom the user follows (#134).
func (c *Client) ShareFriends() ([]Sharee, error) {
	type entry struct {
		SecUID  string `json:"sec_uid"`
		ConvID  string `json:"conv_id"`
		ShortID string `json:"conv_short_id_str"`
	}
	var r struct {
		status
		Recent     []entry  `json:"mix_recent_share_users"`
		Sorted     []entry  `json:"sorted_info"`
		Removed    []entry  `json:"remove_share_panel_info"`
		Followings []imUser `json:"followings"`
	}
	q := fmt.Sprintf("count=50&source=coldup&max_time=%d&min_time=0&need_remove_share_panel=true&need_sorted_info=true&with_fstatus=1", time.Now().UnixMilli())
	if err := c.getJSON("/aweme/v1/web/im/spotlight/relation/", q, &r); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, e := range r.Removed {
		seen[cmp.Or(e.ConvID, e.SecUID)] = true
	}
	var chatted []entry
	var userIDs, groupIDs []string
	take := func(key string, e entry) {
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		chatted = append(chatted, e)
		if e.SecUID != "" {
			userIDs = append(userIDs, e.SecUID)
		} else {
			groupIDs = append(groupIDs, e.ShortID)
		}
	}
	for _, e := range r.Recent {
		take(cmp.Or(e.SecUID, e.ConvID), entry{SecUID: e.SecUID, ShortID: e.ConvID})
	}
	for _, e := range r.Sorted {
		short := cmp.Or(e.ShortID, e.ConvID)
		take(cmp.Or(e.SecUID, short), entry{SecUID: e.SecUID, ShortID: short})
	}
	var byStatus [3][]Sharee
	for _, u := range r.Followings {
		if u.SecUID == "" || seen[u.SecUID] || u.Blocked || u.FollowStatus < 0 || u.FollowStatus > 2 {
			continue
		}
		seen[u.SecUID] = true
		byStatus[u.FollowStatus] = append(byStatus[u.FollowStatus], u.sharee())
	}
	users, err := c.imUsers(userIDs)
	if err != nil {
		return nil, err
	}
	groups, err := c.imGroups(groupIDs)
	if err != nil {
		return nil, err
	}
	var out []Sharee
	for _, e := range chatted {
		if u, ok := users[e.SecUID]; ok && !u.Blocked {
			out = append(out, u.sharee())
		} else if g, ok := groups[e.ShortID]; ok && e.SecUID == "" {
			out = append(out, g)
		}
	}
	return slices.Concat(out, byStatus[2], byStatus[1], byStatus[0]), nil
}

// PrepareShare loads v's page, where ShareTo shares it from, as its share
// panel opens: by the time a friend is picked the page is there, as on the
// web, rather than loaded then (#134).
func (c *Client) PrepareShare(v Video) error {
	writeGate.lock(true)
	defer writeGate.unlock()
	if c.web == nil {
		return errNoWeb
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return c.web.Load(ctx, v.PageURL(), false)
}

// ShareTo sends the video with the given ID to one of ShareFriends in a
// direct message, as the web page's share panel does. With dry it goes as
// far as the message leaving and stops it there, which tests the way
// without sending anything. A 图文 post shares from its own page, /note/.
func (c *Client) ShareTo(sender string, v Video, to Sharee, dry bool) error {
	writeGate.lock(true)
	defer writeGate.unlock()
	if c.web == nil {
		return errNoWeb
	}
	login := c.login.Load()
	accountChanged := errors.New("分享账号已变更，请重新打开分享面板")
	me, err := c.Self()
	if err != nil {
		return err
	}
	if sender == "" || me.ID != sender || login == nil || c.login.Load() != login {
		return accountChanged
	}
	friends, err := c.ShareFriends()
	if err != nil {
		return err
	}
	avatar, err := func() (string, error) {
		users := make([]User, 0, len(friends))
		for _, friend := range friends {
			user := User{Avatar: friend.Avatar}
			if friend.Group == to.Group {
				user.ID = friend.ID
			}
			users = append(users, user)
		}
		return shareRecipientAvatar(users, to.ID)
	}()
	if err != nil {
		return err
	}
	// Allow for page load, the capped list scan and the send acknowledgement.
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	if err := c.web.Load(ctx, v.PageURL(), true); err != nil {
		return err
	}
	defer c.web.Load(context.Background(), "", false) // hidden again, where it is
	webCookies, err := c.web.Cookies()
	if err != nil {
		return err
	}
	request := http.Request{Header: http.Header{"Cookie": {login.cookie}}}
	session, _ := request.Cookie("sessionid")
	matchesSession := false
	for _, cookie := range webCookies {
		if cookie.Name == "sessionid" {
			if session == nil || session.Value == "" || cookie.Value != session.Value {
				return accountChanged
			}
			matchesSession = true
		}
	}
	if !matchesSession || c.login.Load() != login {
		return accountChanged
	}
	args, _ := json.Marshal([]any{to.Name, to.ID, avatar, dry})
	b, err := c.web.Eval(ctx, "const [name, secUID, avatar, dry] = "+string(args)+";\n"+shareJS)
	if err != nil {
		return err
	}
	var r struct {
		OK, Dry bool
		Reply   string
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	switch {
	case r.OK && dry && !r.Dry:
		return errors.New("演练没拦住发送")
	case !r.OK:
		return fmt.Errorf("没分享出去：%.200s", r.Reply)
	}
	c.syncCookies()
	return nil
}

func shareRecipientAvatar(friends []User, secUID string) (string, error) {
	if secUID == "" {
		return "", errors.New("无法确认分享对象的身份")
	}
	matches := 0
	var avatar string
	for _, friend := range friends {
		if friend.ID == secUID {
			matches++
			avatar = shareAvatarKey(friend.Avatar)
		}
	}
	if matches != 1 {
		return "", errors.New("无法唯一确认分享对象，请重新打开分享面板")
	}
	for _, friend := range friends {
		if friend.ID != secUID && avatar != "" && shareAvatarKey(friend.Avatar) == avatar {
			return "", errors.New("分享名单里有多个相同头像，无法确认收件人")
		}
	}
	return avatar, nil
}

const shareAvatarPattern = `aweme-avatar/([^~./?]+)`

var shareAvatarRE = regexp.MustCompile(shareAvatarPattern)

func shareAvatarKey(src string) string {
	if match := shareAvatarRE.FindStringSubmatch(src); match != nil {
		return match[1]
	}
	return ""
}

const shareRecipientJS = `
const currentPath = (node) => {
  const key = Object.keys(node).find(key => key.startsWith('__reactFiber$'));
  const fiber = node[key];
  const hosts = new Set();
  for (const start of [fiber, fiber?.alternate]) {
    for (let ancestor = start; ancestor; ancestor = ancestor.return) {
      if (ancestor.stateNode instanceof Element) hosts.add(ancestor.stateNode);
    }
  }
  let root = fiber;
  while (root?.return) root = root.return;
  const path = [];
  const visit = (fiber) => {
    const host = fiber.stateNode;
    if (host instanceof Element && !hosts.has(host) && !host.contains(node)) return false;
    path.push(fiber);
    if (host === node) return true;
    for (let child = fiber.child; child; child = child.sibling) {
      if (visit(child)) return true;
    }
    path.pop();
    return false;
  };
  const current = root?.stateNode?.current;
  return current && visit(current) ? path : [];
};
const recipientRow = (button, list, buttons, avatar) => {
  let nestedRow;
  for (let row = button.parentElement; row && row !== list; row = row.parentElement) {
    if (buttons.some(other => other !== button && row.contains(other))) break;
    if (row.matches('li, [role="row"], [role="listitem"]') ||
        (row === button.parentElement &&
         [...row.querySelectorAll('img, [role="img"]')].some(img => !button.contains(img)))) return row;
    // A wider unmarked subtree needs the avatar confirmed by the friend list.
    if (!nestedRow && avatar && [...row.querySelectorAll('img')]
        .some(img => !button.contains(img) && avatarKey(img) === avatar)) nestedRow = row;
  }
  return nestedRow;
};
const recipientID = (button, row) => {
  const path = currentPath(button);
  let start = path.findIndex(fiber => fiber.stateNode === row);
  if (start === -1) return '';
  // The row component may own the identity without forwarding it to the DOM.
  // Only follow single-child component boundaries that render this exact row.
  while (start > 0) {
    const parent = path[start - 1], child = path[start];
    if (parent.stateNode instanceof Element || parent.tag === 3 ||
        parent.child !== child || child.sibling) break;
    start--;
  }
  const ids = new Set(path.slice(start).flatMap(({memoizedProps: props}) =>
    [props, props?.user, props?.friend, props?.item].flatMap(user =>
      [user?.sec_uid, user?.secUid]).filter(id => typeof id === 'string' && id.length)));
  return ids.size === 1 ? ids.values().next().value : '';
};
const avatarKey = img => (String(img.currentSrc || img.src).match(new RegExp("` + shareAvatarPattern + `")) || [])[1];
const rowAvatar = row => JSON.stringify([...new Set([...row.querySelectorAll('img')]
  .map(avatarKey).filter(Boolean))].sort());
const recipientRows = (list, buttons, avatar) => {
  const actions = buttons.filter(button => list.contains(button));
  return actions.flatMap(button => {
    const row = recipientRow(button, list, actions, avatar);
    return row ? [{button, row, id: recipientID(button, row), avatar: rowAvatar(row)}] : [];
  });
};
const avatarConflict = (list, avatar, rows, images) => {
  if (!avatar) return false;
  for (const img of list.querySelectorAll('img')) {
    const key = avatarKey(img);
    if (key !== avatar || img.getBoundingClientRect().width <= 0) continue;
    if (!images.has(img)) images.set(img, new Set());
    const id = rows.find(({row}) => row.contains(img))?.id;
    if (id) images.get(img).add(id);
  }
  return new Set([...images].flatMap(([img, ids]) => ids.size ? [...ids] : [img])).size > 1;
};
`

// shareJS, in the video's page, opens its share panel as hovering the share
// button does, finds the friend's row, scrolling the list on for rows it has
// not drawn yet, clicks its 分享 and reads what the message's sending (imapi
// /v1/message/send, protobuf) answered: status is field 3, its message
// field 4. The row's committed React path supplies the recipient's sec_uid.
const shareJS = `
const sleep = (ms) => new Promise(r => setTimeout(r, ms));
const decode = (b) => {
  let i = 0, st = -1, msg = "";
  const varint = () => { let x = 0, s = 0, c; do { c = b[i++]; x += (c & 0x7f) * 2 ** s; s += 7; } while (c & 0x80); return x; };
  while (i < b.length) {
    const k = varint(), f = Math.floor(k / 8), t = k & 7;
    if (t == 0) { const v = varint(); if (f == 3) st = v; }
    else if (t == 2) { const n = varint(); if (f == 4) msg = new TextDecoder().decode(b.slice(i, i + n)); i += n; }
    else if (t == 1) i += 8; else if (t == 5) i += 4; else break;
  }
  return { ok: st === 0, reply: st === 0 ? "OK" : "status " + st + " " + msg };
};
const norm = (s) => s.replace(/\s+/g, "").replace(/｜/g, "|");
const leaves = (root, text) => [...root.querySelectorAll("*")].filter(e => e.children.length === 0 && norm(e.textContent) === norm(text) && e.getBoundingClientRect().width > 0);
const panelOf = () => { let p = leaves(document, "分享给朋友")[0]; while (p && !p.querySelector("input")) p = p.parentElement; return p; };
` + shareRecipientJS + `
const listOf = (panel, buttons) => {
  const lists = new Set(buttons.map(button => {
    let nearest;
    for (let node = button.parentElement; node && node !== panel; node = node.parentElement) {
      if (!/auto|scroll/.test(getComputedStyle(node).overflowY)) continue;
      nearest ??= node;
      if (node.scrollHeight > node.clientHeight) return node;
    }
    return nearest || panel;
  }));
  return lists.size === 1 ? lists.values().next().value : undefined;
};
// The message leaves by fetch or XMLHttpRequest, which the page's own
// scripts wrapped as it loaded: these wrap theirs, to see it, or stop it.
const isSend = (u) => /imapi\.douyin\.com\/v1\/message\/send/.test(String(u));
window.__mdShare = undefined;
window.__mdDry = dry;
if (!window.__mdHooked) {
  window.__mdHooked = true;
  const of = window.fetch;
  window.fetch = function (input, init) {
    if (!isSend(typeof input === "string" ? input : input && input.url)) return of.apply(this, arguments);
    if (window.__mdDry) { window.__mdShare = { ok: true, dry: true, reply: "演练：发送已拦下" }; return Promise.reject(new TypeError("blocked")); }
    return of.apply(this, arguments).then(r => { r.clone().arrayBuffer().then(b => { window.__mdShare = window.__mdDecode(new Uint8Array(b)); }); return r; });
  };
  const open = XMLHttpRequest.prototype.open, send = XMLHttpRequest.prototype.send;
  XMLHttpRequest.prototype.open = function (m, u) { this.__mdSend = isSend(u); return open.apply(this, arguments); };
  XMLHttpRequest.prototype.send = function () {
    if (!this.__mdSend) return send.apply(this, arguments);
    if (window.__mdDry) { window.__mdShare = { ok: true, dry: true, reply: "演练：发送已拦下" }; return; }
    this.addEventListener("loadend", () => {
      const r = this.response;
      window.__mdShare = r instanceof ArrayBuffer ? window.__mdDecode(new Uint8Array(r)) : { ok: this.status === 200, reply: "HTTP " + this.status };
    });
    return send.apply(this, arguments);
  };
}
window.__mdDecode = decode;
let icon;
for (let i = 0; i < 40 && !icon; i++) { await sleep(500); icon = document.querySelector('[data-e2e="video-share-icon-container"]'); }
if (!icon) return { reply: "视频页没载入分享按钮" };
document.querySelectorAll("video").forEach(v => { v.muted = true; v.pause(); });
const hover = (e) => { for (const t of ["pointerover", "pointerenter", "mouseover", "mouseenter", "mousemove"]) e.dispatchEvent(new MouseEvent(t, { bubbles: t !== "mouseenter" && t !== "pointerenter", cancelable: true, view: window })); };
hover(icon);
let activePanel, activeList, targetTop, target, height, top, scanned = false;
let missed = 0, stable = 0, delay = 200;
const images = new Map();
const avatarsDiffer = (a, b) => a !== '[]' && b !== '[]' && a !== b;
const scanStart = Date.now();
const maxDeadline = scanStart + 120000;
let deadline = scanStart + 35000;
for (let attempt = 0; Date.now() < deadline; attempt++) {
  await sleep(delay);
  const panel = panelOf();
  const buttons = panel ? leaves(panel, "分享") : [];
  const list = panel && listOf(panel, buttons);
  if (!list) {
    stable = 0;
    if (++missed >= (activePanel ? 8 : 40)) break;
    if (!panel && !activePanel) attempt === 3 ? icon.click() : hover(icon);
    continue;
  }
  missed = 0;
  if (panel !== activePanel || list !== activeList) {
    activePanel = panel;
    activeList = list;
    images.clear();
    targetTop = target = height = top = undefined;
    stable = 0;
    if (list.scrollTop) { list.scrollTop = 0; continue; }
  }
  const rows = recipientRows(list, buttons, avatar);
  const matches = rows.filter(({id}) => id && id === secUID);
  if (matches.length > 1 || (matches.length && target &&
      (avatarsDiffer(target.avatar, matches[0].avatar) ||
       ((target.avatar === '[]' || matches[0].avatar === '[]') && target.row !== matches[0].row)))) {
    return { reply: "分享面板里有多个相同账号，无法确认收件人" };
  }
  if (matches.length && !target) {
    target = matches[0];
    targetTop = list.scrollTop;
  }
  if (matches.length && target.avatar === '[]') target.avatar = matches[0].avatar;
  if (avatarConflict(list, avatar, rows, images)) return { reply: "分享面板里有多个相同头像，无法确认收件人" };
  const end = Math.max(0, list.scrollHeight - list.clientHeight);
  const step = Math.max(1, Math.floor(list.clientHeight / 2));
  // A step waits 150ms. Budget a second step's wait per sample plus
  // panel startup and settling at the bottom.
  deadline = Math.min(maxDeadline, Math.max(deadline, scanStart + 10000 + Math.ceil(end / step) * 300));
  const atEnd = list.scrollTop >= end - 1;
  stable = atEnd && height === list.scrollHeight && top === list.scrollTop ? stable + 1 : 0;
  if (stable >= 4) { scanned = true; break; }
  height = list.scrollHeight;
  top = list.scrollTop;
  delay = atEnd ? 500 : 150;
  if (!atEnd) list.scrollTop = Math.min(end, top + step);
}
if (!activePanel) return { reply: "分享面板没打开" };
if (!scanned) return { reply: "未能检查完整分享名单" };
if (targetTop === undefined) return { reply: "抖音的分享面板里无法确认「" + name + "」的身份" };
if (activeList.scrollTop !== targetTop) {
  activeList.scrollTop = targetTop;
  await sleep(500);
}
const finalButtons = leaves(activePanel, "分享");
if (panelOf() !== activePanel || listOf(activePanel, finalButtons) !== activeList) return { reply: "分享名单已变更" };
const finalRows = recipientRows(activeList, finalButtons, avatar);
const finalMatches = finalRows.filter(({id}) => id && id === secUID);
if (avatarConflict(activeList, avatar, finalRows, images)) return { reply: "分享面板里有多个相同头像，无法确认收件人" };
if (finalMatches.length !== 1) return { reply: "分享名单已变更，无法确认收件人" };
const {button, row} = finalMatches[0];
if (recipientRow(button, activeList, finalButtons, avatar) !== row || recipientID(button, row) !== secUID ||
    avatarsDiffer(rowAvatar(row), target.avatar)) {
  return { reply: "分享名单已变更，无法确认收件人" };
}
button.click();
for (let i = 0; i < 200 && window.__mdShare === undefined; i++) await sleep(100);
return window.__mdShare || { reply: "等了 20 秒没见到发送" };
`

// DeleteDanmaku takes back a bullet comment of the user's own, by its ID,
// as the web page's menu on it does (user_type 1: its sender).
func (c *Client) DeleteDanmaku(danmakuID string) error {
	q := url.Values{"app_name": {"aweme"}, "format": {"json"}, "user_type": {"1"}, "danmaku_id": {danmakuID}}
	return c.post("/aweme/v1/web/danmaku/delete_v2/", q.Encode(), "", form)
}

// DanmakuRef is a bullet comment as its sender may take it back.
type DanmakuRef struct {
	ID, Text string
	At       time.Duration
}

// MyDanmaku finds the bullet comments the user (uid, User.UID) left on the
// video with the given ID, of length dur, reading it 32 seconds at a time.
func (c *Client) MyDanmaku(id, uid string, dur time.Duration) ([]DanmakuRef, error) {
	var out []DanmakuRef
	for from := time.Duration(0); from < dur; from += 32 * time.Second {
		var r struct {
			status
			List []struct {
				ID     string `json:"danmaku_id"`
				User   string `json:"user_id"`
				Text   string
				Offset int64 `json:"offset_time"`
			} `json:"danmaku_list"`
		}
		q := fmt.Sprintf("format=json&group_id=%s&item_id=%s&start_time=%d&end_time=%d", id, id, from.Milliseconds(), (from + 32*time.Second).Milliseconds())
		if err := c.getJSON("/aweme/v1/web/danmaku/get_v2/", q, &r); err != nil {
			return out, err
		}
		for _, d := range r.List {
			if d.User == uid {
				out = append(out, DanmakuRef{d.ID, d.Text, time.Duration(d.Offset) * time.Millisecond})
			}
		}
	}
	return out, nil
}
