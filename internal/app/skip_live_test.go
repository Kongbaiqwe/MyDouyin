package app

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/testutil"
)

func testLiveVideo(id, author string) dy.Video {
	return dy.Video{
		ID:     id,
		Desc:   "直播间 " + id,
		Author: author,
		Live:   &dy.Live{RoomID: id, WebRID: "web-" + id, Viewers: "128"},
	}
}

func testNormalVideo(id, desc string) dy.Video {
	return dy.Video{
		ID:       id,
		Desc:     desc,
		Author:   "作者",
		Duration: 30 * time.Second,
	}
}

func waitPosted(t *testing.T, a *app, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Fatal("timed out waiting for posted updates")
}

// Toggling "跳过直播开关" in 设置 -> 播放 persists to settings.json and reloads
// on next launch; a legacy settings.json without skipLive defaults to false.
func TestSkipLiveSettingsPersistence(t *testing.T) {
	dir := testutil.PersistentTempDir(t)

	legacyFile := filepath.Join(dir, "legacy.json")
	if err := os.WriteFile(legacyFile, []byte(`{"autoNext":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := &app{}
	legacy.loadSettings(legacyFile)
	if legacy.skipLive || legacy.current().SkipLive {
		t.Fatalf("legacy settings without skipLive should default to false, got %v", legacy.skipLive)
	}

	file := filepath.Join(dir, "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.skipLive {
		t.Fatal("default skipLive should be false")
	}

	tt := newTester(a)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("跳过直播") {
		t.Fatalf("play settings missing 跳过直播: %q", tt.Texts())
	}
	if err := tt.Click("跳过直播开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.skipLive {
		t.Fatal("clicking 跳过直播开关 did not enable skipLive")
	}

	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), `"skipLive": true`) {
		t.Fatalf("settings.json missing skipLive=true: %s, err=%v", b, err)
	}

	reloaded := &app{}
	reloaded.loadSettings(file)
	if !reloaded.skipLive || !reloaded.current().SkipLive {
		t.Fatalf("reloaded skipLive = %v, want true", reloaded.skipLive)
	}
}

// With skipLive enabled, mixed feeds filter out live rooms, auto-fetch past
// all-live batches, stop after maxEmptySkipBatches on an infinite all-live
// source, and leave the dedicated 直播 tab completely unfiltered.
func TestSkipLiveFeedFilteringAndLiveTabUnaffected(t *testing.T) {
	batches := [][]dy.Video{
		{testLiveVideo("live-1", "主播1"), testLiveVideo("live-2", "主播2")},
		{testLiveVideo("live-3", "主播3"), testNormalVideo("v-1", "正常视频1"), testNormalVideo("v-2", "正常视频2")},
		{},
	}
	var calls atomic.Int32
	feed := &page{
		title: "推荐",
		next: func() ([]dy.Video, error) {
			i := int(calls.Add(1)) - 1
			if i >= len(batches) {
				return nil, nil
			}
			return batches[i], nil
		},
	}
	liveTab := &page{
		title:    "直播",
		grid:     true,
		liveOnly: true,
		next: func() ([]dy.Video, error) {
			return []dy.Video{testLiveVideo("room-1", "官方主播")}, nil
		},
	}
	a := withRoots(&app{pages: []*page{feed}, live: liveTab, posted: make(chan func(), 32)})
	a.setSkipLive(true)

	a.more(feed)
	waitPosted(t, a, func() bool { return len(feed.list) == 2 })
	if feed.list[0].v.ID != "v-1" || feed.list[1].v.ID != "v-2" {
		t.Fatalf("filtered feed = [%s, %s], want [v-1, v-2]", feed.list[0].v.ID, feed.list[1].v.ID)
	}
	if calls.Load() < 2 {
		t.Fatalf("expected auto-fetch past all-live first batch, got %d calls", calls.Load())
	}

	// Dedicated 直播 tab keeps live rooms even with skipLive enabled.
	a.more(liveTab)
	waitPosted(t, a, func() bool { return len(liveTab.list) == 1 })
	if liveTab.list[0].v.Live == nil || liveTab.list[0].v.ID != "room-1" {
		t.Fatalf("live tab filtered unexpectedly: %+v", liveTab.list[0].v)
	}

	// Infinite all-live source stops after maxEmptySkipBatches without looping forever.
	var infCalls atomic.Int32
	infFeed := &page{
		title: "推荐",
		next: func() ([]dy.Video, error) {
			n := infCalls.Add(1)
			return []dy.Video{testLiveVideo(fmt.Sprintf("inf-%d", n), "主播")}, nil
		},
	}
	b := withRoots(&app{pages: []*page{infFeed}, posted: make(chan func(), 64)})
	b.setSkipLive(true)
	b.more(infFeed)
	waitPosted(t, b, func() bool { return infCalls.Load() >= maxEmptySkipBatches && !infFeed.fetching })
	// Extra frames/fill calls must not restart infinite fetching.
	b.fill()
	time.Sleep(40 * time.Millisecond)
	for len(b.posted) > 0 {
		(<-b.posted)()
	}
	if got := infCalls.Load(); got != maxEmptySkipBatches {
		t.Fatalf("infinite all-live source fetched %d batches, want %d", got, maxEmptySkipBatches)
	}
	if len(infFeed.list) != 0 {
		t.Fatalf("infinite all-live source appended %d items, want 0", len(infFeed.list))
	}
}

func TestDouyinRecommendationDeduplicatesAndRefills(t *testing.T) {
	first := dy.Video{ID: "first"}
	second := dy.Video{ID: "second"}
	var calls atomic.Int32
	feed := &page{grid: true, next: func() ([]dy.Video, error) {
		switch calls.Add(1) {
		case 1:
			return []dy.Video{first, first}, nil
		case 3:
			return []dy.Video{first, second, second}, nil
		default:
			return []dy.Video{first}, nil
		}
	}}
	a := &app{feed: feed, pages: []*page{feed}, posted: make(chan func(), 16)}
	a.more(feed)
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 1 || feed.list[0].v.ID != first.ID {
		t.Fatalf("first batch should contain only %q once, got %d items", first.ID, len(feed.list))
	}
	a.more(feed)
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 2 || feed.list[1].v.ID != second.ID || calls.Load() != 3 {
		t.Fatalf("expected refill with %q after a duplicate batch, got %d items in %d calls", second.ID, len(feed.list), calls.Load())
	}
	a.more(feed)
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 2 || calls.Load() != 3+maxEmptySkipBatches || feed.msg == "" {
		t.Fatalf("expected bounded duplicate retries, got %d items in %d calls, message %q", len(feed.list), calls.Load(), feed.msg)
	}
	a.empty(feed)
	a.more(feed)
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 0 || !strings.Contains(feed.msg, "看过的视频") {
		t.Fatalf("refresh should still exclude watched videos, got %d items, message %q", len(feed.list), feed.msg)
	}
}

func TestDouyinRecommendationPauseInPlayer(t *testing.T) {
	for _, count := range []int{1, 2} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			feed := stub("推荐", count)
			feed.done, feed.idx = false, count-1
			for i, entry := range feed.list {
				entry.v.ID = fmt.Sprint(i)
			}
			var calls atomic.Int32
			feed.next = func() ([]dy.Video, error) {
				calls.Add(1)
				return []dy.Video{{ID: "0"}}, nil
			}
			a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})
			a.fill()
			waitPosted(t, a, func() bool { return !feed.fetching })
			a.step(1)
			tt := newTester(a)
			tt.Frame()
			if feed.idx != count-1 || feed.msg == "" || !tt.HasText(feed.msg) {
				t.Fatalf("expected visible pause notice on last video, idx=%d, msg=%q, texts=%q", feed.idx, feed.msg, tt.Texts())
			}
			r, found := tt.Find(feed.msg)
			// At 1100x760 the stage starts at y=56. The notice has 8px padding.
			if !found || r.Y-8 < 94 || r.Y-8 > 98 || r.W <= 0 || r.H <= 0 {
				t.Fatalf("pause notice should be at stage top + 40, got %+v (found=%v)", r, found)
			}
			t.Logf("pause notice text rect: %+v", r)
			x, y := r.X+r.W/2, r.Y+r.H/2
			tt.ClickAt(x, y)
			tt.Advance(doubleClickWait + time.Millisecond)
			if !a.paused {
				t.Fatal("clicking the pause notice did not pause the video")
			}
			tt.ClickAt(x, y)
			tt.Advance(doubleClickWait + time.Millisecond)
			if a.paused {
				t.Fatal("clicking the pause notice again did not resume the video")
			}
			if count == 2 {
				a.step(-1)
				if feed.idx != 0 || feed.fetching || calls.Load() != maxEmptySkipBatches {
					t.Fatalf("stepping back changed pause state: idx=%d fetching=%v calls=%d", feed.idx, feed.fetching, calls.Load())
				}
			}
		})
	}
}

func TestDouyinRecommendationPlayerKeepsSourcePause(t *testing.T) {
	for _, dir := range []int{-1, 1} {
		t.Run(fmt.Sprint(dir), func(t *testing.T) {
			feed := stub("推荐", 2)
			feed.done = false
			feed.list[0].v.ID, feed.list[1].v.ID = "first", "second"
			first := feed.list[0].v
			var calls atomic.Int32
			feed.next = func() ([]dy.Video, error) {
				calls.Add(1)
				return []dy.Video{first}, nil
			}
			a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})
			a.fill()
			waitPosted(t, a, func() bool { return !feed.fetching })
			player := &page{from: feed, fromGen: feed.gen, list: feed.list, idx: (1 - dir) / 2}
			a.open(player)
			a.step(dir)
			if player.idx != (1+dir)/2 || feed.emptyBatches != maxEmptySkipBatches || feed.fetching || calls.Load() != maxEmptySkipBatches {
				t.Fatalf("stepping reopened source budget: idx=%d empty=%d fetching=%v calls=%d", player.idx, feed.emptyBatches, feed.fetching, calls.Load())
			}
		})
	}
}

func TestDouyinFollowingPause(t *testing.T) {
	video := testNormalVideo("video", "普通视频")
	var calls atomic.Int32
	follow := &page{title: "关注", next: func() ([]dy.Video, error) {
		calls.Add(1)
		return []dy.Video{video}, nil
	}}
	a := withRoots(&app{pages: []*page{stub("推荐", 0), follow}, skipLive: true, posted: make(chan func(), 16)})
	a.follow = follow
	a.fill()
	waitPosted(t, a, func() bool { return !follow.fetching })
	if !strings.Contains(follow.msg, "没有新内容") || calls.Load() != 1+maxEmptySkipBatches || len(follow.list) != 1 ||
		follow.emptyBatches != maxEmptySkipBatches || follow.liveOnlyBatches != 0 {
		t.Fatalf("expected a pause after repeats on 关注: msg=%q calls=%d len=%d empty=%d live=%d",
			follow.msg, calls.Load(), len(follow.list), follow.emptyBatches, follow.liveOnlyBatches)
	}
	tt := newTester(a)
	tt.Frame()
	if r, ok := tt.Find(follow.msg); !ok || r.Y-8 < 94 || r.Y-8 > 98 {
		t.Fatalf("missing top pause notice on 关注: rect=%+v found=%v", r, ok)
	}
}

func TestDouyinFollowingPauseAcrossRounds(t *testing.T) {
	live := testLiveVideo("room", "主播")
	first := testNormalVideo("first", "第一条")
	second := testNormalVideo("second", "第二条")
	for _, tc := range []struct {
		name     string
		video    dy.Video
		wantLive int
		wantText string
	}{
		{"live", live, maxEmptySkipBatches, "都是直播"},
		{"duplicate", first, 0, "没有新内容"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			follow := stub("关注", 2)
			follow.done = false
			follow.list[0].v, follow.list[1].v = first, second
			var calls atomic.Int32
			follow.next = func() ([]dy.Video, error) {
				if calls.Add(1) <= maxEmptySkipBatches {
					return []dy.Video{live}, nil
				}
				return []dy.Video{tc.video}, nil
			}
			a := withRoots(&app{pages: []*page{stub("推荐", 0), follow}, skipLive: true, posted: make(chan func(), 16)})
			a.follow = follow
			a.fill()
			waitPosted(t, a, func() bool { return !follow.fetching })
			if follow.idx != 0 || calls.Load() != maxEmptySkipBatches || follow.emptyBatches != maxEmptySkipBatches ||
				follow.liveOnlyBatches != maxEmptySkipBatches || !strings.Contains(follow.msg, "都是直播") {
				t.Fatalf("first pause: idx=%d calls=%d empty=%d live=%d msg=%q",
					follow.idx, calls.Load(), follow.emptyBatches, follow.liveOnlyBatches, follow.msg)
			}

			a.step(1)
			waitPosted(t, a, func() bool { return !follow.fetching })
			tt := newTester(a)
			tt.Frame()
			r, found := tt.Find(follow.msg)
			t.Logf("second pause: idx=%d calls=%d empty=%d live=%d msg=%q textY=%v found=%v",
				follow.idx, calls.Load(), follow.emptyBatches, follow.liveOnlyBatches, follow.msg, r.Y, found)
			if follow.idx != 1 || len(follow.list) != 2 || calls.Load() != 2*maxEmptySkipBatches ||
				follow.emptyBatches != maxEmptySkipBatches || follow.liveOnlyBatches != tc.wantLive ||
				!strings.Contains(follow.msg, tc.wantText) || !found || r.Y-8 < 94 || r.Y-8 > 98 {
				t.Fatalf("expected a second-round top pause notice containing %q with live=%d", tc.wantText, tc.wantLive)
			}
		})
	}
}

func TestDouyinFollowingEmptyResponseEndsPagination(t *testing.T) {
	var calls atomic.Int32
	follow := &page{title: "关注", next: func() ([]dy.Video, error) {
		calls.Add(1)
		return nil, nil
	}}
	a := withRoots(&app{pages: []*page{stub("推荐", 0), follow}, skipLive: true, posted: make(chan func(), 16)})
	a.follow = follow
	a.fill()
	waitPosted(t, a, func() bool { return !follow.fetching })
	if !follow.done || calls.Load() != 1 || follow.emptyBatches != 0 {
		t.Fatalf("empty 关注 response should end pagination: done=%v calls=%d empty=%d", follow.done, calls.Load(), follow.emptyBatches)
	}
}

func TestDouyinRecommendationEnablesSkipLiveAfterRepeats(t *testing.T) {
	original := testNormalVideo("original", "普通视频")
	newVideo := testNormalVideo("new", "新视频")
	var calls atomic.Int32
	feed := &page{title: "推荐", next: func() ([]dy.Video, error) {
		if calls.Add(1) == 2+maxEmptySkipBatches {
			return []dy.Video{newVideo}, nil
		}
		return []dy.Video{original}, nil
	}}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})
	a.fill()
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 1 || feed.list[0].v.Live != nil || feed.emptyBatches != maxEmptySkipBatches ||
		feed.liveOnlyBatches != 0 || !strings.Contains(feed.msg, "看过的视频") || calls.Load() != 1+maxEmptySkipBatches {
		t.Fatalf("expected a pure repeat pause: len=%d empty=%d live=%d msg=%q calls=%d",
			len(feed.list), feed.emptyBatches, feed.liveOnlyBatches, feed.msg, calls.Load())
	}
	a.setSkipLive(true)
	if !a.skipLive || !feed.fetching || feed.emptyBatches != 0 || feed.liveOnlyBatches != 0 || feed.msg != "" {
		t.Fatalf("enabling skip on repeats should immediately resume: enabled=%v fetching=%v empty=%d live=%d msg=%q",
			a.skipLive, feed.fetching, feed.emptyBatches, feed.liveOnlyBatches, feed.msg)
	}
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 2 || feed.list[1].v.ID != newVideo.ID || calls.Load() != 2+2*maxEmptySkipBatches {
		t.Fatalf("expected a new video after enabling skip: len=%d calls=%d", len(feed.list), calls.Load())
	}
}

func TestDouyinRecommendationDisablesSkipLiveFromSettings(t *testing.T) {
	room := testLiveVideo("room", "主播")
	var calls atomic.Int32
	feed := &page{title: "推荐", next: func() ([]dy.Video, error) {
		calls.Add(1)
		return []dy.Video{room}, nil
	}}
	a := withRoots(&app{pages: []*page{feed}, skipLive: true, posted: make(chan func(), 16)})
	a.fill()
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 0 || !strings.Contains(feed.msg, "都是直播") || calls.Load() != maxEmptySkipBatches {
		t.Fatalf("expected an all-live pause: len=%d msg=%q calls=%d", len(feed.list), feed.msg, calls.Load())
	}
	tt := newTester(a)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("跳过直播开关"); err != nil {
		t.Fatal(err)
	}
	if a.skipLive || !feed.fetching || feed.msg != "" {
		t.Fatalf("settings switch should immediately resume: enabled=%v fetching=%v msg=%q", a.skipLive, feed.fetching, feed.msg)
	}
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 1 || feed.list[0].v.Live == nil || feed.list[0].v.ID != room.ID || calls.Load() != 1+2*maxEmptySkipBatches {
		t.Fatalf("expected the live room to return: len=%d calls=%d", len(feed.list), calls.Load())
	}
}

func TestDouyinRecommendationKeepsRepeatedVideosWithoutID(t *testing.T) {
	video := testNormalVideo("", "无 ID 视频")
	var calls atomic.Int32
	feed := &page{title: "推荐", next: func() ([]dy.Video, error) {
		if calls.Add(1) <= 2 {
			return []dy.Video{video}, nil
		}
		return nil, nil
	}}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})
	a.fill()
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 2 {
		t.Fatalf("expected both records without tracking an empty ID: len=%d", len(feed.list))
	}
}

func TestDouyinPauseNoticeAboveStageIndicator(t *testing.T) {
	feed := stub("推荐", 1)
	feed.emptyBatches, feed.msg = maxEmptySkipBatches, "接连几批没有新内容"
	a := withRoots(&app{pages: []*page{feed}})
	tt := newTester(a)
	tt.Frame()
	notice, found := tt.Find(feed.msg)
	if !found {
		t.Fatal("pause notice missing")
	}
	a.indicator.label = "倍速提示"
	tt.Frame()
	label, found := tt.Find(a.indicator.label)
	if !found {
		t.Fatal("stage indicator missing")
	}
	// Sample the overlapping backgrounds, left of the notice's centered text.
	x, y := int(label.X+label.W/2), int(notice.Y+12)
	if got := tt.Image().RGBAAt(x, y); got != (color.RGBA{28, 28, 28, 255}) {
		t.Fatalf("pause background should cover the stage indicator at (%d,%d), got %v", x, y, got)
	}
	t.Logf("pause background at (%d,%d): {28 28 28 255}", x, y)
}

func TestDouyinRecommendationRestartsWhenSkipLiveChanges(t *testing.T) {
	live := testLiveVideo("room", "主播")
	video := testNormalVideo("video", "普通视频")
	var calls atomic.Int32
	feed := &page{title: "推荐", next: func() ([]dy.Video, error) {
		if calls.Add(1) == 2+maxEmptySkipBatches {
			return []dy.Video{video}, nil
		}
		return []dy.Video{live}, nil
	}}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})
	a.fill()
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 1 || calls.Load() != 1+maxEmptySkipBatches {
		t.Fatalf("expected pause on one live room, len=%d calls=%d", len(feed.list), calls.Load())
	}
	a.setSkipLive(true)
	if !feed.fetching || len(feed.list) != 0 || feed.msg != "" {
		t.Fatalf("enabling skip should prune the room and resume fetching, len=%d msg=%q fetching=%v", len(feed.list), feed.msg, feed.fetching)
	}
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 1 || feed.list[0].v.ID != video.ID || !strings.Contains(feed.msg, "都是直播") {
		t.Fatalf("expected a new video and an all-live pause, len=%d msg=%q", len(feed.list), feed.msg)
	}
	a.setSkipLive(false)
	if !feed.fetching || feed.msg != "" {
		t.Fatalf("disabling skip should resume fetching, msg=%q fetching=%v", feed.msg, feed.fetching)
	}
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 2 || feed.list[1].v.ID != live.ID {
		t.Fatalf("expected the previously pruned room to return, len=%d", len(feed.list))
	}
}

func TestDouyinRecommendationClassifiesWholePauseStreak(t *testing.T) {
	video := testNormalVideo("video", "普通视频")
	var calls atomic.Int32
	feed := &page{title: "推荐", next: func() ([]dy.Video, error) {
		if calls.Add(1) == 1+maxEmptySkipBatches {
			return []dy.Video{testLiveVideo("room", "主播")}, nil
		}
		return []dy.Video{video}, nil
	}}
	a := withRoots(&app{pages: []*page{feed}, skipLive: true, posted: make(chan func(), 16)})
	a.fill()
	waitPosted(t, a, func() bool { return !feed.fetching })
	if !strings.Contains(feed.msg, "没有新内容") || calls.Load() != 1+maxEmptySkipBatches {
		t.Fatalf("expected a generic pause after mixed batches, msg=%q calls=%d", feed.msg, calls.Load())
	}
}

func TestDouyinRecommendationRefillsAfterEmptyResponse(t *testing.T) {
	var calls atomic.Int32
	feed := &page{title: "推荐", next: func() ([]dy.Video, error) {
		if calls.Add(1) == 2 {
			return []dy.Video{testNormalVideo("video", "普通视频")}, nil
		}
		return nil, nil
	}}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})
	a.fill()
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) != 1 || feed.done || calls.Load() != 2+maxEmptySkipBatches || !strings.Contains(feed.msg, "看过的视频") {
		t.Fatalf("expected recovery from the first empty batch and a bounded pause later, len=%d done=%v calls=%d msg=%q", len(feed.list), feed.done, calls.Load(), feed.msg)
	}
}

// The mixed-feed preview's skip button advances immediately, clears the old
// comment sheet, and saves the setting. The dedicated live tab has no skip button.
func TestSkipLivePreviewAndImmediateSkip(t *testing.T) {
	file := filepath.Join(testutil.PersistentTempDir(t), "settings.json")
	feed := stub("推荐", 2)
	feed.list[0].v = testLiveVideo("live-cur", "主播A")
	feed.list[1].v = testNormalVideo("v-next", "下一条普通视频")
	feed.list[0].loading = false
	ready(t, feed.list[1])

	liveTab := stub("直播", 1)
	liveTab.grid = true
	liveTab.playing = true
	liveTab.liveOnly = true
	liveTab.list[0].v = testLiveVideo("live-tab-1", "直播页主播")
	ready(t, liveTab.list[0])

	a := withRoots(&app{
		pages:    []*page{feed},
		live:     liveTab,
		sheet:    &sheet{v: feed.list[0].v},
		liveChat: &liveRoomView{room: feed.list[0].v.Live},
	})
	a.loadSettings(file)

	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("跳过直播") {
		t.Fatalf("mixed-feed preview missing 跳过直播 button: %q", tt.Texts())
	}

	if err := tt.Click("跳过直播"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.skipLive {
		t.Fatal("clicking 跳过直播 did not turn skipLive on")
	}
	if len(feed.list) != 1 || feed.idx != 0 || feed.list[0].v.ID != "v-next" {
		t.Fatalf("after skip: len=%d idx=%d cur=%v", len(feed.list), feed.idx, feed.list)
	}
	if a.liveChat != nil {
		t.Fatal("a.liveChat was not closed after skipping live room")
	}
	if a.sheet != nil {
		t.Fatal("a.sheet was not cleared after skipping live room")
	}
	if !tt.HasText("下一条普通视频") {
		t.Fatalf("next non-live video not shown after skip: %q", tt.Texts())
	}
	if !tt.HasText("已开启跳过直播，可在「设置 → 播放」关闭") {
		t.Fatalf("expected skip-live toast, got texts: %q", tt.Texts())
	}
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), `"skipLive": true`) {
		t.Fatalf("clicking 跳过直播 did not persist skipLive: %s, err=%v", b, err)
	}

	// Dedicated live tab (liveOnly=true) must NOT show the "跳过直播" chip,
	// even when skipLive is off.
	a.setSkipLive(false)
	a.pages = []*page{liveTab}
	tt.Frame()
	if _, ok := tt.Find("跳过直播"); ok {
		t.Fatalf("liveOnly page must not show 跳过直播 chip: %q", tt.Texts())
	}
}

// Turning skipLive ON while watching a normal video surrounded by live rooms
// keeps the current video playing uninterrupted and steps straight to the next
// non-live video.
func TestSkipLivePreservesCurrentVideoAndStepsOverPruned(t *testing.T) {
	feed := stub("推荐", 5)
	feed.list[0].v = testNormalVideo("v0", "视频0")
	feed.list[1].v = testLiveVideo("live1", "主播1")
	feed.list[2].v = testNormalVideo("v2", "视频2")
	feed.list[3].v = testLiveVideo("live3", "主播3")
	feed.list[4].v = testNormalVideo("v4", "视频4")
	feed.idx = 2
	ready(t, feed.list[2])
	ready(t, feed.list[4])
	playingVP := feed.list[2].vp

	a := withRoots(&app{pages: []*page{feed}})
	a.fill()
	a.setSkipLive(true)

	if len(feed.list) != 3 || feed.idx != 1 || feed.list[feed.idx].v.ID != "v2" {
		t.Fatalf("after pruning: len=%d idx=%d curID=%s", len(feed.list), feed.idx, feed.list[feed.idx].v.ID)
	}
	if feed.list[feed.idx].vp != playingVP || !feed.list[feed.idx].vp.Playing() {
		t.Fatal("current non-live video was interrupted when enabling skipLive")
	}

	a.lastNav = time.Time{}
	a.step(1)
	if feed.idx != 2 || feed.list[feed.idx].v.ID != "v4" {
		t.Fatalf("step(1) landed on idx=%d id=%s, want v4", feed.idx, feed.list[feed.idx].v.ID)
	}
}

// Turning skipLive ON when the current live room is the only/last item in a
// non-done feed triggers fetching the next page and lands on the first non-live
// video that arrives.
func TestSkipLiveLastItemFetchesNextBatch(t *testing.T) {
	nextBatch := make(chan []dy.Video, 1)
	feed := &page{
		title: "推荐",
		list: []*slot{
			{v: testLiveVideo("only-live", "主播"), loading: true},
		},
		next: func() ([]dy.Video, error) {
			return <-nextBatch, nil
		},
	}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})

	a.setSkipLive(true)
	if len(feed.list) != 0 || feed.idx != 0 {
		t.Fatalf("pruned last live room: len=%d idx=%d, want 0/0", len(feed.list), feed.idx)
	}
	if !feed.fetching {
		t.Fatal("pruning the only item in a non-done feed did not start fetching next batch")
	}

	nextBatch <- []dy.Video{
		testLiveVideo("next-live", "主播2"),
		testNormalVideo("arrived-v1", "新拉到的视频"),
	}
	close(nextBatch)
	waitPosted(t, a, func() bool { return !feed.fetching })
	if feed.idx != 0 || feed.list[0].v.ID != "arrived-v1" {
		t.Fatalf("after next batch arrived: idx=%d id=%s, want 0/arrived-v1", feed.idx, feed.list[0].v.ID)
	}
}

// A feed whose batches are all live rooms stops fetching after
// maxEmptySkipBatches and says so where 载入中… would otherwise stay forever.
func TestSkipLiveAllLiveBatchesStopWithMessage(t *testing.T) {
	var fetches atomic.Int32
	feed := &page{
		title: "推荐",
		next: func() ([]dy.Video, error) {
			n := fetches.Add(1)
			return []dy.Video{testLiveVideo(fmt.Sprintf("live-%d", n), "主播")}, nil
		},
	}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})
	a.skipLive = true
	a.more(feed)
	waitPosted(t, a, func() bool { return feed.msg != "" && !feed.fetching })
	if got := fetches.Load(); got != maxEmptySkipBatches {
		t.Fatalf("fetched %d batches, want %d", got, maxEmptySkipBatches)
	}
	if !strings.Contains(feed.msg, "直播") || len(feed.list) != 0 {
		t.Fatalf("msg=%q len=%d, want a 直播 message and no items", feed.msg, len(feed.list))
	}
	a.more(feed)
	if feed.fetching {
		t.Fatal("more fetched again after the cap without a refresh")
	}
	a.setSkipLive(false)
	if !feed.fetching || feed.msg != "" {
		t.Fatalf("disabling skip on an empty paused feed should fetch immediately, msg=%q fetching=%v", feed.msg, feed.fetching)
	}
	waitPosted(t, a, func() bool { return !feed.fetching })
	if len(feed.list) == 0 || feed.list[0].v.Live == nil {
		t.Fatal("expected a live room after disabling skip")
	}
}
