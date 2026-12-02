package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

func TestDouyinLivePreviewEnterAndReturnToFeed(t *testing.T) {
	feed := stub("推荐", 3)
	first, preview, next := feed.list[0], feed.list[1], feed.list[2]
	first.v = testNormalVideo("before", "前一条短视频")
	next.v = testNormalVideo("after", "后一条短视频")
	preview.v = testLiveVideo("11", "测试主播")
	preview.v.Live.WebRID = "111"
	preview.v.Cover = "https://images.test/live-cover.png"
	preview.loading = false
	ready(t, first)

	var refreshes, streams atomic.Int32
	a := withRoots(&app{
		pages: []*page{feed}, posted: make(chan func(), 16), volume: 0.65, signedIn: true,
		fetchLiveRoom: func(_ context.Context, rid string) (dy.Video, error) {
			refreshes.Add(1)
			return dy.Video{Live: &dy.Live{RoomID: "11", WebRID: rid, Viewers: "256", HLS: "https://streams.test/room.m3u8"}}, nil
		},
		openLive: func(context.Context, string, bool) (players, error) {
			streams.Add(1)
			vp, err := ui.NewVideoPlayer(still{})
			return players{vp: vp}, err
		},
	})
	cover := samplePNG(t, 32, 24)
	a.img = newImages(func(string) ([]byte, error) { return cover, nil }, a.post)
	t.Cleanup(func() {
		for _, p := range a.pages {
			for _, s := range p.list {
				a.release(s)
			}
		}
		a.closeLiveRoom()
	})
	a.fill()
	tt := newTester(a)
	if !first.vp.Playing() || !tt.HasText(first.v.Desc) {
		t.Fatal("the short video before the live item did not play")
	}
	assertPreview := func(wantCalls int32) {
		t.Helper()
		if a.cur() != feed || feed.idx != 1 || preview.loading || preview.vp != nil || a.liveChat != nil || refreshes.Load() != wantCalls || streams.Load() != wantCalls {
			t.Fatalf("preview started room work or lost the feed position: idx=%d loading=%v fetches=%d streams=%d", feed.idx, preview.loading, refreshes.Load(), streams.Load())
		}
		if !tt.HasText(preview.v.Desc) || !tt.HasText("直播预览 · 128 人在看") || !tt.HasText("进入直播间") {
			t.Fatalf("preview metadata or entry missing: %v", tt.Texts())
		}
		for _, text := range []string{"直播互动", "送礼", "暂停"} {
			if _, ok := tt.Find(text); ok {
				t.Fatalf("preview showed a room control: %q", text)
			}
		}
	}
	tt.Key(0, ui.KeyDown)
	assertPreview(0)
	waitPosted(t, a, func() bool {
		pic := a.img.m[preview.v.Cover]
		return pic != nil && pic.bmp != nil
	})
	tt.ClickAt(650, 300)
	tt.Key(0, ui.KeySpace)
	assertPreview(0)
	if a.paused || a.muted || a.volume != 0.65 {
		t.Fatal("preview changed the playback or audio preferences")
	}

	a.lastNav = time.Time{}
	ready(t, next)
	tt.Scroll(650, 300, 0, 6)
	if feed.idx != 2 || !next.vp.Playing() || !tt.HasText(next.v.Desc) {
		t.Fatal("wheel on the preview did not advance to the next playing video")
	}
	a.lastNav = time.Time{}
	tt.Key(0, ui.KeyUp)
	assertPreview(0)
	if err := tt.Click("进入直播间"); err != nil {
		t.Fatal(err)
	}
	p := a.cur()
	if p == feed || !p.isLiveOnly() || len(p.list) != 1 {
		t.Fatal("entry did not open a page for just the selected room")
	}
	s := p.list[0]
	waitPosted(t, a, func() bool { return s.vp != nil })
	if refreshes.Load() != 1 || streams.Load() != 1 || !s.vp.Playing() || s.v.Live == preview.v.Live || s.v.Live.Viewers != "256" {
		t.Fatal("explicit entry did not refresh and play the selected room independently of the preview")
	}

	// The tester has no native window. Supply an active room interaction view
	// to exercise its UI and cancellation when returning to the feed.
	cancelled := false
	a.liveChat = &liveRoomView{room: s.v.Live, signedIn: true, started: time.Now(), cancel: func() { cancelled = true }}
	tt.Frame()
	if !tt.HasText("直播互动") || !tt.HasText("直播中 · 256 人在看") {
		t.Fatalf("room player or interaction missing: %v", tt.Texts())
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	assertPreview(1)
	if s.vp != nil || !cancelled {
		t.Fatal("leaving the room did not release playback and cancel interactions")
	}
}

func TestDouyinLivePreviewFeaturedCardDoesNotStartStream(t *testing.T) {
	p := stub("精选", 3)
	p.grid = true
	s := p.list[0]
	s.v = testLiveVideo("51", "精选主播")
	s.loading = false
	a := withRoots(&app{pages: []*page{p}})
	a.picks = p
	a.fill()
	tt := newTester(a)
	if s.loadGen != 0 || s.loading || !tt.HasText(s.v.Desc) || !tt.HasText("128 人在看") {
		t.Fatalf("featured live card loaded a player or hid metadata: %v", tt.Texts())
	}
	if err := tt.Click(s.v.Desc); err != nil {
		t.Fatal(err)
	}
	if !p.playing || a.cur() != p || s.loadGen != 0 || s.loading || !tt.HasText("进入直播间") {
		t.Fatal("featured live card did not open a static preview")
	}
}
