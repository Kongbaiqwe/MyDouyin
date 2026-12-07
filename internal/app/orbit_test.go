package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

func TestTikTokAccountCard(t *testing.T) {
	feed := &page{title: "For You", done: true}
	a := withRoots(&app{pages: []*page{feed}, signedIn: true, me: dy.User{ID: "MS4w_me", Name: "Me", Handle: "ikun", Following: 5}})
	a.mode, a.ttFeed = modeTikTok, feed
	a.mine = map[string]*page{"作品": {title: "作品"}, "喜欢": {title: "喜欢"}, "收藏": {title: "收藏"}}
	tt := newTester(a)
	pic, ok := tt.Find("Me")
	if !ok {
		t.Fatal("no account picture in the top bar")
	}
	tt.Move(pic.X+pic.W/2, pic.Y+pic.H/2)
	tt.Frame()
	if !tt.HasText("@ikun") || tt.HasText("抖音号 ikun") {
		t.Fatalf("the card should name the account by its @handle: %q", tt.Texts())
	}
	if !tt.HasText("我的收藏") || !tt.HasText("我的作品") || tt.HasText("观看历史") || tt.HasText("稍后再看") {
		t.Fatalf("the card should list only TikTok's lists: %q", tt.Texts())
	}
}

// #25: 关注 and 粉丝 on the account card, and on 我的's own header, open
// the lists, each fetched as its tab first shows and a page more as it
// scrolls to its end. An account in them is a press away from its videos,
// and its button follows or unfollows it.
func TestRelationsDialog(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var following, followers atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/passport/web/account/info/":
			_, _ = w.Write([]byte(`{"message":"success","data":{"user_id_str":"1","sec_user_id":"MS4w_me","username":"ikun","screen_name":"Me"}}`))
		case r.URL.Path == "/api/user/detail/":
			_, _ = w.Write([]byte(`{"statusCode":0,"userInfo":{"user":{"id":"1","uniqueId":"ikun","nickname":"Me","secUid":"MS4w_me"}}}`))
		case r.URL.Path == "/api/user/list/" && q.Get("scene") == "21":
			following.Add(1)
			_, _ = w.Write([]byte(`{"statusCode":0,"hasMore":false,"userList":[{"user":{"id":"8","uniqueId":"dave","nickname":"Dave","secUid":"MS4w_dave","relation":1}}]}`))
		case r.URL.Path == "/api/user/list/" && q.Get("scene") == "67" && q.Get("minCursor") == "0":
			followers.Add(1)
			var us []string
			for i := range 15 {
				us = append(us, fmt.Sprintf(`{"user":{"id":"%d","uniqueId":"f%d","nickname":"Fan%d","secUid":"MS4w_f%d","signature":"hello"}}`, 100+i, i, i, i))
			}
			fmt.Fprintf(w, `{"statusCode":0,"hasMore":true,"maxCursor":2,"minCursor":1,"userList":[%s]}`, strings.Join(us, ","))
		case r.URL.Path == "/api/user/list/" && q.Get("scene") == "67":
			followers.Add(1)
			_, _ = w.Write([]byte(`{"statusCode":0,"hasMore":false,"maxCursor":2,"minCursor":1,"userList":[{"user":{"id":"7","uniqueId":"carol","nickname":"Carol","secUid":"MS4w_carol"}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c, err := tiktok.New()
	if err != nil {
		t.Fatal(err)
	}
	c.SetBaseURLForTest(srv.URL)

	feed := &page{title: "For You", done: true}
	a := withRoots(&app{pages: []*page{feed}, signedIn: true, posted: make(chan func(), 64), me: dy.User{ID: "MS4w_me", Name: "Me", Handle: "ikun", Following: 1, Followers: 16}})
	a.tt, a.mode, a.ttFeed = c, modeTikTok, feed
	a.mine = map[string]*page{"作品": {title: "作品", grid: true, done: true}, "喜欢": {title: "喜欢"}, "收藏": {title: "收藏"}}
	var opened string
	a.openAuthorFn = func(_ *page, name, id, _ string) { opened = name + "|" + id }
	var sent []string
	a.setFollowed = func(uid, sec string, on bool) (int, error) {
		sent = append(sent, fmt.Sprintf("%s:%v", sec, on))
		return 0, nil
	}
	tt := newTester(a)
	pump := func(done func() bool) {
		t.Helper()
		drain(t, a, func() bool { tt.Frame(); return done() })
	}

	// From the card: 粉丝, its first page alone.
	pic, _ := tt.Find("Me")
	tt.Move(pic.X+pic.W/2, pic.Y+pic.H/2)
	tt.Frame()
	if err := tt.Click("查看粉丝"); err != nil {
		t.Fatal(err)
	}
	pump(func() bool { return tt.HasText("Fan0") })
	time.Sleep(50 * time.Millisecond) // a second page, wrongly asked for, would be here
	for len(a.posted) > 0 {
		(<-a.posted)()
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !a.relations.open || tt.HasText("@ikun") || followers.Load() != 1 || following.Load() != 0 {
		t.Fatalf("open=%v cardShown=%v followers=%d following=%d", a.relations.open, tt.HasText("@ikun"), followers.Load(), following.Load())
	}

	// Scrolled to its end: the next page.
	box, _ := tt.Find("Fan0")
	tt.Scroll(box.X, box.Y+100, 0, 600)
	pump(func() bool { return tt.HasText("Carol") })

	// 关注: fetched as its tab shows; each account's button unfollows it.
	if err := tt.Click("关注列表"); err != nil {
		t.Fatal(err)
	}
	pump(func() bool { return tt.HasText("Dave") })
	time.Sleep(50 * time.Millisecond)
	for len(a.posted) > 0 {
		(<-a.posted)()
	}
	tt.Frame()
	if following.Load() != 1 || tt.HasText("载入中…") {
		t.Fatalf("关注 fetched %d times: its end should be known without asking again", following.Load())
	}
	if err := tt.Click("取消关注"); err != nil {
		t.Fatal(err)
	}
	pump(func() bool { return !a.followBusy["MS4w_dave"] }) // set by the press, cleared once sent
	if len(sent) != 1 || sent[0] != "MS4w_dave:false" {
		t.Fatalf("follow sent %v", sent)
	}

	// An account pressed: its videos, the dialog gone.
	if err := tt.Click("Dave"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if opened != "Dave|MS4w_dave" || a.relations.open {
		t.Fatalf("opened %q, dialog open %v", opened, a.relations.open)
	}

	// 我的's own header opens it too.
	a.pages = []*page{a.mine["作品"]}
	a.mineTab = "作品"
	tt.Move(10, 700)
	tt.Frame()
	if err := tt.Click("查看关注"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.relations.open || a.relations.tab != relFollowing {
		t.Fatalf("我的's 关注 did not open its list: %+v", a.relations)
	}
}

// On Douyin the card's 粉丝 lists the account's followers too, past the
// empty first page Douyin answers.
func TestDouyinFollowersFromCard(t *testing.T) {
	c, asked := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/aweme/v1/web/user/follower/list/":
			fmt.Fprint(w, `{"status_code":0}`)
		case r.URL.Query().Get("max_time") == "0":
			fmt.Fprint(w, `{"status_code":0,"followers":[],"has_more":true,"min_time":1796202000}`)
		default:
			fmt.Fprint(w, `{"status_code":0,"followers":[{"sec_uid":"MS4w_a","nickname":"甲","signature":"签名"}],"has_more":false,"min_time":1761052763}`)
		}
	})
	feed := &page{title: "推荐", done: true}
	a := withRoots(&app{c: c, pages: []*page{feed}, signedIn: true, posted: make(chan func(), 64), me: dy.User{ID: "MS4w_me", Name: "我", Followers: 1}})
	a.mine = map[string]*page{"作品": {title: "作品"}}
	tt := newTester(a)
	pic, _ := tt.Find("我")
	tt.Move(pic.X+pic.W/2, pic.Y+pic.H/2)
	tt.Frame()
	if err := tt.Click("查看粉丝"); err != nil {
		t.Fatal(err)
	}
	drain(t, a, func() bool { tt.Frame(); return tt.HasText("甲") && tt.HasText("签名") })
	for _, u := range asked() {
		if u.Path == "/aweme/v1/web/user/follower/list/" && u.Query().Get("sec_user_id") != "MS4w_me" {
			t.Fatalf("asked for %s", u)
		}
	}
}
