package hub

import (
	"context"
	"douyin/internal/testutil"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func at(min int) time.Time {
	return time.Date(2026, 11, 30, 10, min, 0, 0, time.UTC)
}

func TestRecordUpsertsByKey(t *testing.T) {
	l, err := OpenLog("")
	if err != nil {
		t.Fatal(err)
	}
	l.Record(Item{Source: Douyin, ID: "a", Title: "旧标题", Cover: "c1", Progress: 3 * time.Second})
	l.Record(Item{Source: Douyin, ID: "a", Progress: 9 * time.Second})
	got := l.Recent(0)
	if len(got) != 1 {
		t.Fatalf("want one entry, got %d", len(got))
	}
	if got[0].Progress != 9*time.Second {
		t.Fatalf("progress = %v, want the further 9s", got[0].Progress)
	}
	if got[0].Title != "旧标题" || got[0].Cover != "c1" {
		t.Fatalf("metadata lost on re-record: %+v", got[0])
	}
}

func TestRecentNewestFirst(t *testing.T) {
	l, _ := OpenLog("")
	l.Record(Item{Source: Douyin, ID: "a", WatchedAt: at(1)})
	l.Record(Item{Source: Bili, ID: "b", WatchedAt: at(3)})
	l.Record(Item{Source: Hongguo, ID: "c", WatchedAt: at(2)})
	got := l.Recent(0)
	want := []string{"b", "c", "a"}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("order = %v at %d, want %v", got[i].ID, i, want)
		}
	}
	if lim := l.Recent(2); len(lim) != 2 || lim[0].ID != "b" {
		t.Fatalf("limit ignored: %+v", lim)
	}
}

func TestMergeKeepsBothSides(t *testing.T) {
	local := []Item{
		{Source: Douyin, ID: "a", Title: "标题", Progress: 20 * time.Second, WatchedAt: at(5)},
		{Source: Bili, ID: "b", Title: "本地", WatchedAt: at(1)},
	}
	server := []Item{
		{Source: Douyin, ID: "a", Title: "服务端标题", Author: "作者", Progress: 40 * time.Second, WatchedAt: at(9)},
		{Source: YouTube, ID: "c", Title: "服务端", WatchedAt: at(7)},
	}
	got := Merge(local, server)
	if len(got) != 3 {
		t.Fatalf("want 3 merged entries, got %d: %+v", len(got), got)
	}
	if got[0].ID != "a" {
		t.Fatalf("newest first = %s, want a", got[0].ID)
	}
	a := got[0]
	if a.Title != "服务端标题" || a.Author != "作者" || a.Progress != 40*time.Second {
		t.Fatalf("server entry did not win metadata: %+v", a)
	}
	if b := got[2]; b.ID != "b" || b.Title != "本地" {
		t.Fatalf("local entry lost: %+v", b)
	}
}

// Douyin's and YouTube's histories keep no watch time: their items must not
// jump ahead of what was really watched just now, nor take a local item's
// time away, and they keep the order the site gave them.
func TestMergeUndatedServerGoesLast(t *testing.T) {
	local := []Item{
		{Source: Hongguo, ID: "h", WatchedAt: at(9)},
		{Source: Douyin, ID: "seen", WatchedAt: at(3)},
	}
	server := []Item{
		{Source: Douyin, ID: "z-old"},
		{Source: Douyin, ID: "seen", Title: "服务端标题"},
		{Source: Douyin, ID: "a-older"},
	}
	got := Merge(local, server)
	var ids []string
	for _, it := range got {
		ids = append(ids, it.ID)
	}
	want := []string{"h", "seen", "z-old", "a-older"}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("order = %v, want %v", ids, want)
		}
	}
	if got[1].WatchedAt != at(3) || got[1].Title != "服务端标题" {
		t.Fatalf("seen = %+v", got[1])
	}
}

// A series moving on to its next episode shows that episode's progress, not
// the further one of the episode before.
func TestRecordNextEpisodeTakesItsProgress(t *testing.T) {
	l, _ := OpenLog("")
	l.Record(Item{Source: Hongguo, ID: "s", Episode: 4, Progress: 5 * time.Minute, Duration: 6 * time.Minute, WatchedAt: at(1)})
	l.Record(Item{Source: Hongguo, ID: "s", Episode: 5, Progress: 10 * time.Second, WatchedAt: at(2)})
	got := l.Recent(0)[0]
	if got.Episode != 5 || got.Progress != 10*time.Second || got.Duration != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestRecordSearchDedupesAndCaps(t *testing.T) {
	l, _ := OpenLog("")
	l.RecordSearch("  猫  ", Douyin)
	l.RecordSearch("猫", Bili)
	if got := l.Searches(0); len(got) != 1 || got[0].Source != Bili {
		t.Fatalf("repeat should move to front with the new source: %+v", got)
	}
	for i := 0; i < maxSearches+5; i++ {
		l.RecordSearch(string(rune('a'+i%26))+string(rune('0'+i/26)), Douyin)
	}
	if got := l.Searches(0); len(got) != maxSearches {
		t.Fatalf("cap = %d, want %d", len(got), maxSearches)
	}
	l.RecordSearch("   ", Hongguo) // blank ignored
	if got := l.Searches(0); len(got) != maxSearches {
		t.Fatalf("blank search stored")
	}
}

func TestForgetSearch(t *testing.T) {
	l, _ := OpenLog("")
	l.RecordSearch("猫", Douyin)
	l.RecordSearch("狗", Bili)
	l.ForgetSearch("猫")
	if got := l.Searches(0); len(got) != 1 || got[0].Text != "狗" {
		t.Fatalf("after forgetting one: %+v", got)
	}
	l.ForgetSearch("")
	if got := l.Searches(0); len(got) != 0 {
		t.Fatalf("after clearing: %+v", got)
	}
}

// Clearing a source drops its local records and hides what its site's own
// history still holds from before the clear, dated or not; what is watched
// after shows again. Clear("") does every source, and the clear survives a
// restart.
func TestClearHidesUpToNow(t *testing.T) {
	path := filepath.Join(testutil.PersistentTempDir(t), "hub.json")
	l, _ := OpenLog(path)
	now := at(10)
	l.now = func() time.Time { return now }
	l.Record(Item{Source: Douyin, ID: "d1", WatchedAt: at(5)})
	l.Record(Item{Source: Bili, ID: "b1", WatchedAt: at(6)})
	l.Clear(Douyin)
	if got := l.Recent(0); len(got) != 1 || got[0].ID != "b1" {
		t.Fatalf("after clearing 抖音: %+v", got)
	}
	server := []Item{
		{Source: Douyin, ID: "old", WatchedAt: at(9)},
		{Source: Douyin, ID: "undated"},
		{Source: Douyin, ID: "new", WatchedAt: at(11)},
		{Source: Bili, ID: "b2", WatchedAt: at(8)},
	}
	if got := ids(l.Visible(server)); got != "new b2" {
		t.Fatalf("visible = %q", got)
	}
	if err := l.Flush(); err != nil {
		t.Fatal(err)
	}
	again, _ := OpenLog(path)
	if got := ids(again.Visible(server)); got != "new b2" {
		t.Fatalf("visible after reopen = %q", got)
	}
	t.Cleanup(func() {
		if err := again.Flush(); err != nil {
			t.Error(err)
		}
	})
	again.now = func() time.Time { return at(12) }
	again.Clear("")
	if got := len(again.Recent(0)); got != 0 {
		t.Fatalf("after clearing all: %d left", got)
	}
	if got := ids(again.Visible(server)); got != "" {
		t.Fatalf("visible after clearing all = %q", got)
	}
}

func ids(items []Item) string {
	var s []string
	for _, it := range items {
		s = append(s, it.ID)
	}
	return strings.Join(s, " ")
}

func TestLogPersists(t *testing.T) {
	path := filepath.Join(testutil.PersistentTempDir(t), "hub.json")
	l, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	l.Record(Item{Source: YouTube, ID: "v1", Title: "视频", Progress: 42 * time.Second})
	l.RecordSearch("golang", YouTube)
	if err := l.Flush(); err != nil {
		t.Fatal(err)
	}
	again, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	got := again.Recent(0)
	if len(got) != 1 || got[0].ID != "v1" || got[0].Progress != 42*time.Second {
		t.Fatalf("reloaded = %+v", got)
	}
	if s := again.Searches(0); len(s) != 1 || s[0].Text != "golang" {
		t.Fatalf("searches reloaded = %+v", s)
	}
}

func TestLegacySourcesHiddenButPreserved(t *testing.T) {
	path := filepath.Join(testutil.PersistentTempDir(t), "hub.json")
	data := []byte(`{"version":1,"watched":[
		{"src":"tiktok","id":"kept","at":"2026-11-30T10:00:00Z"},
		{"src":"renren","id":"rr","at":"2026-11-30T10:01:00Z"},
		{"src":"tvbox","id":"tv","at":"2026-11-30T10:02:00Z"},
		{"src":"unknown","id":"other","at":"2026-11-30T10:03:00Z"}
	],"searches":[
		{"src":"tiktok","q":"kept","at":"2026-11-30T10:00:00Z"},
		{"src":"renren","q":"rr","at":"2026-11-30T10:01:00Z"},
		{"src":"tvbox","q":"tv","at":"2026-11-30T10:02:00Z"},
		{"src":"unknown","q":"other","at":"2026-11-30T10:03:00Z"}
	]}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Recent(1); len(got) != 1 || got[0].Source != TikTok {
		t.Fatalf("visible history = %+v", got)
	}
	if got := l.Searches(1); len(got) != 1 || got[0].Source != TikTok {
		t.Fatalf("visible searches = %+v", got)
	}
	if got := Merge(l.Recent(0), []Item{{Source: "unknown", ID: "x"}}); len(got) != 1 || got[0].Source != TikTok {
		t.Fatalf("merged history = %+v", got)
	}

	l.Record(Item{Source: Douyin, ID: "new"})
	l.RecordSearch("rr", Douyin)
	l.ForgetSearch("")
	if err := l.Flush(); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved logFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Watched) != 5 || len(saved.Searches) != 3 {
		t.Fatalf("saved log = %+v", saved)
	}
	for _, q := range saved.Searches {
		if q.Source.Supported() {
			t.Fatalf("visible search survived clearing: %+v", q)
		}
	}
}

type fakeProvider struct {
	src     Source
	recent  []Item
	search  []Item
	recentE error
	searchE error
}

func (f fakeProvider) Source() Source { return f.src }
func (f fakeProvider) Recent(context.Context) ([]Item, error) {
	return f.recent, f.recentE
}
func (f fakeProvider) Search(context.Context, string) ([]Item, error) {
	return f.search, f.searchE
}

func TestSearchAllGroupsAndClips(t *testing.T) {
	ps := []Provider{
		fakeProvider{src: Douyin, search: []Item{{Source: Douyin, ID: "1"}, {Source: Douyin, ID: "2"}, {Source: Douyin, ID: "3"}}},
		fakeProvider{src: Bili, searchE: errors.New("boom")},
		fakeProvider{src: YouTube},
	}
	secs := map[Source]Section{}
	var mu sync.Mutex
	SearchAll(context.Background(), ps, "q", 2, func(s Section) {
		mu.Lock()
		defer mu.Unlock()
		secs[s.Source] = s
	})
	if len(secs) != 3 {
		t.Fatalf("sections = %d", len(secs))
	}
	if len(secs[Douyin].Items) != 2 {
		t.Fatalf("clip = %d, want 2", len(secs[Douyin].Items))
	}
	if secs[Bili].Err == "" {
		t.Fatal("error not reported")
	}
	if len(secs[YouTube].Items) != 0 || secs[YouTube].Err != "" {
		t.Fatalf("empty source = %+v", secs[YouTube])
	}
}

// blockingProvider's search never returns, as a site's that ignores ctx.
type blockingProvider struct{ fakeProvider }

func (blockingProvider) Search(context.Context, string) ([]Item, error) { select {} }

// A site that never answers ends with the others' deadline, so its section
// stops saying 搜索中 and the search returns.
func TestSearchAllEndsSitesThatIgnoreTheDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	var got Section
	SearchAll(ctx, []Provider{blockingProvider{fakeProvider{src: TikTok}}}, "q", 6, func(s Section) { got = s })
	if got.Source != TikTok || got.Err != ErrTimeout {
		t.Fatalf("section = %+v", got)
	}
}

func TestRecentAllKeepsGoingPastFailures(t *testing.T) {
	ps := []Provider{
		fakeProvider{src: Douyin, recentE: errors.New("no login")},
		fakeProvider{src: YouTube, recent: []Item{{Source: YouTube, ID: "v"}}},
	}
	items, errs := RecentAll(context.Background(), ps)
	if len(items) != 1 || len(errs) != 1 {
		t.Fatalf("items=%v errs=%v", items, errs)
	}
}
