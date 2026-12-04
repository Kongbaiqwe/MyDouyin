package app

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// A live room scrolled onto in a mixed feed plays on the stage at once:
// refreshed when stale, streamed with the app's sound, and alone — no room
// chat, danmaku or gifts are connected until a click on the picture opens
// the room's own page; 返回 comes back to the same feed position and releases
// the room's player and interaction. The picture enters the room while the
// pause is the bar's own button at the bottom left.
func TestDouyinLivePreviewStreamsAndEntersRoom(t *testing.T) {
	feed := stub("推荐", 3)
	first, preview, next := feed.list[0], feed.list[1], feed.list[2]
	first.v = testNormalVideo("before", "前一条短视频")
	next.v = testNormalVideo("after", "后一条短视频")
	preview.v = testLiveVideo("11", "测试主播")
	preview.v.Live.WebRID = "111"
	preview.v.Live.HLS = "https://streams.test/card.m3u8"
	preview.v.Live.Streams = []dy.LiveStream{{FLV: "https://streams.test/card.flv", URL: preview.v.Live.HLS}}
	preview.v.Cover = "https://images.test/live-cover.png"
	preview.v.Poster = "https://images.test/live-cover.png"
	preview.loading = false
	ready(t, first)

	var refreshes, streams atomic.Int32
	allowRefresh := make(chan struct{})
	opened := make(chan string, 8)
	a := withRoots(&app{
		pages: []*page{feed}, posted: make(chan func(), 16), volume: 0.65, signedIn: true,
		fetchLiveRoom: func(ctx context.Context, rid string) (dy.Video, error) {
			refreshes.Add(1)
			select {
			case <-allowRefresh:
			case <-ctx.Done():
				return dy.Video{}, ctx.Err()
			}
			return dy.Video{Live: &dy.Live{RoomID: "11", WebRID: rid, Viewers: "256", HLS: "https://streams.test/room.m3u8",
				Streams: []dy.LiveStream{{FLV: "https://streams.test/room.flv", URL: "https://streams.test/room.m3u8"}}}}, nil
		},
		openLive: func(_ context.Context, url string, _ bool) (players, error) {
			streams.Add(1)
			opened <- url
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

	// The preview plays the stream and refreshes the stale room once.
	a.lastNav = time.Time{}
	tt.Key(0, ui.KeyDown)
	waitPosted(t, a, func() bool { return preview.vp != nil && !preview.loading })
	if url := <-opened; url != "https://streams.test/card.flv" || !preview.vp.Playing() || preview.v.Live.Viewers != "128" {
		t.Fatalf("preview did not play the card URL while refresh was pending: %s", url)
	}
	player := preview.vp
	close(allowRefresh)
	waitPosted(t, a, func() bool { return !preview.liveFreshAt.IsZero() })
	if preview.vp != player || preview.v.Live.HLS != "https://streams.test/room.m3u8" {
		t.Fatal("refresh did not update the room URL without restarting the active player")
	}
	tt.Frame()
	if a.cur() != feed || feed.idx != 1 || !preview.vp.Playing() || refreshes.Load() != 1 || streams.Load() != 1 {
		t.Fatalf("preview did not stream in place: idx=%d playing=%v fetches=%d streams=%d",
			feed.idx, preview.vp.Playing(), refreshes.Load(), streams.Load())
	}
	if a.liveChat != nil {
		t.Fatal("preview connected the room's interaction session")
	}
	for _, text := range []string{preview.v.Desc, "直播预览 · 256 人在看", "暂停", "直播中 · 256 人在看"} {
		if !tt.HasText(text) {
			t.Fatalf("preview missing %q: %v", text, tt.Texts())
		}
	}
	if tt.HasText("进入直播间") {
		t.Fatalf("preview still showed the room-entry button: %v", tt.Texts())
	}
	for _, text := range []string{"直播互动", "送礼", "弹幕"} {
		if _, ok := tt.Find(text); ok {
			t.Fatalf("preview showed a room control: %q", text)
		}
	}
	if a.muted || a.volume != 0.65 || a.paused {
		t.Fatalf("preview changed the playback preferences: muted=%v volume=%v paused=%v", a.muted, a.volume, a.paused)
	}

	// It pauses and resumes as any short video on the way: space, or the
	// bar's own button at the bottom left. A click on the picture opens the
	// room instead.
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !a.paused || preview.vp.Playing() {
		t.Fatal("space did not pause the preview")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.paused || !preview.vp.Playing() {
		t.Fatal("space did not resume the preview")
	}
	if err := tt.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.paused || preview.vp.Playing() {
		t.Fatal("the bottom-left button did not pause the preview")
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.paused || !preview.vp.Playing() {
		t.Fatal("the bottom-left button did not resume the preview")
	}

	// Stepping away releases its stream; stepping back streams again without
	// asking the room twice inside the freshness window.
	a.lastNav = time.Time{}
	ready(t, next)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if feed.idx != 2 || !next.vp.Playing() || preview.vp != nil {
		t.Fatal("stepping past the preview did not release it and play the next video")
	}
	a.lastNav = time.Time{}
	tt.Key(0, ui.KeyUp)
	waitPosted(t, a, func() bool { return preview.vp != nil && !preview.loading })
	tt.Frame()
	if feed.idx != 1 || !preview.vp.Playing() || refreshes.Load() != 1 || streams.Load() != 2 {
		t.Fatalf("the preview did not come back: playing=%v fetches=%d streams=%d",
			preview.vp.Playing(), refreshes.Load(), streams.Load())
	}

	// A click on the picture opens an independent room page: the copy is
	// refreshed and streamed again, while the feed preview has let go of its
	// player.
	tt.ClickAt(650, 300)
	tt.Frame()
	p := a.cur()
	if p == feed || !p.isLiveOnly() || len(p.list) != 1 {
		t.Fatal("entry did not open a page for just the selected room")
	}
	s := p.list[0]
	waitPosted(t, a, func() bool { return s.vp != nil && !s.loading })
	tt.Frame()
	if refreshes.Load() != 2 || streams.Load() != 3 || !s.vp.Playing() ||
		s.v.Live == preview.v.Live || s.v.Live.Viewers != "256" || preview.vp != nil {
		t.Fatalf("room entry did not refresh and play independently: playing=%v fetches=%d streams=%d viewers=%s",
			s.vp.Playing(), refreshes.Load(), streams.Load(), s.v.Live.Viewers)
	}

	// The tester has no native window. Supply an active room interaction view
	// to exercise its UI and cancellation when returning to the feed.
	cancelled := false
	a.liveChat = &liveRoomView{room: s.v.Live, roomID: s.v.Live.RoomID, signedIn: true, started: time.Now(), cancel: func() { cancelled = true }}
	tt.Frame()
	if !tt.HasText("直播互动") || !tt.HasText("直播中 · 256 人在看") {
		t.Fatalf("room player or interaction missing: %v", tt.Texts())
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	waitPosted(t, a, func() bool { return preview.vp != nil && !preview.loading })
	tt.Frame()
	if a.cur() != feed || feed.idx != 1 || !preview.vp.Playing() || refreshes.Load() != 2 || streams.Load() != 4 {
		t.Fatalf("back did not restore the preview: idx=%d playing=%v fetches=%d streams=%d",
			feed.idx, preview.vp.Playing(), refreshes.Load(), streams.Load())
	}
	if s.vp != nil || !cancelled || a.liveChat != nil {
		t.Fatal("leaving the room did not release playback and cancel interactions")
	}
	for _, step := range []string{"scroll back to preview", "enter the room", "return to feed"} {
		if url := <-opened; url != "https://streams.test/room.flv" {
			t.Fatalf("%s opened %s, want refreshed FLV", step, url)
		}
	}
}

func TestDouyinLivePreviewRefreshOutcome(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"failure", errors.New("temporary failure")},
		{"ended", dy.ErrLiveEnded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := stub("preview", 1)
			s := p.list[0]
			s.v = testLiveVideo("11", "host")
			s.v.Live.HLS = "https://streams.test/card.m3u8"
			s.loading = false
			allowRefresh := make(chan struct{})
			a := withRoots(&app{
				pages: []*page{p}, posted: make(chan func(), 16),
				fetchLiveRoom: func(ctx context.Context, _ string) (dy.Video, error) {
					select {
					case <-allowRefresh:
						return dy.Video{}, tc.err
					case <-ctx.Done():
						return dy.Video{}, ctx.Err()
					}
				},
				openLive: func(context.Context, string, bool) (players, error) {
					vp, err := ui.NewVideoPlayer(still{})
					return players{vp: vp}, err
				},
			})
			t.Cleanup(func() { a.release(s) })
			a.fill()
			waitPosted(t, a, func() bool { return s.vp != nil })
			player := s.vp
			close(allowRefresh)
			waitPosted(t, a, func() bool { return s.liveRefreshCancel == nil })
			if errors.Is(tc.err, dy.ErrLiveEnded) {
				if s.vp != nil || !s.v.Live.Ended || !errors.Is(s.err, dy.ErrLiveEnded) {
					t.Fatal("explicit end did not stop the preview")
				}
			} else if s.vp != player || !s.vp.Playing() || s.err != nil || !s.liveFreshAt.IsZero() {
				t.Fatal("temporary refresh failure interrupted playback")
			}
		})
	}
}

// 精选's featured card is a grid cover until pressed; as the first card of
// the page it plays its live stream silent, as it did before the preview,
// and pressing it opens the same streaming preview: the bar's pause at the
// bottom left, no separate room-entry button, the picture itself entering
// the room.
func TestDouyinLivePreviewFeaturedCardStreamsSilently(t *testing.T) {
	p := stub("精选", 3)
	p.grid = true
	s := p.list[0]
	s.v = testLiveVideo("51", "精选主播")
	s.loading = false

	var refreshes, streams atomic.Int32
	a := withRoots(&app{
		pages: []*page{p}, posted: make(chan func(), 16),
		fetchLiveRoom: func(_ context.Context, rid string) (dy.Video, error) {
			refreshes.Add(1)
			return dy.Video{Live: &dy.Live{RoomID: "51", WebRID: rid, Viewers: "256", HLS: "https://streams.test/room.m3u8"}}, nil
		},
		openLive: func(context.Context, string, bool) (players, error) {
			streams.Add(1)
			vp, err := ui.NewVideoPlayer(still{})
			return players{vp: vp}, err
		},
	})
	a.picks = p
	a.img = newImages(func(string) ([]byte, error) { return samplePNG(t, 32, 24), nil }, a.post)
	t.Cleanup(func() {
		for _, x := range p.list {
			a.release(x)
		}
		a.closeLiveRoom()
	})
	a.fill()
	waitPosted(t, a, func() bool { return s.vp != nil && !s.loading })
	tt := newTester(a)
	tt.Frame()
	if !s.vp.Playing() || refreshes.Load() != 1 || streams.Load() != 1 || !tt.HasText("256 人在看") {
		t.Fatalf("featured live card did not play its stream: playing=%v fetches=%d streams=%d: %v",
			s.vp.Playing(), refreshes.Load(), streams.Load(), tt.Texts())
	}
	if err := tt.Click(s.v.Desc); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !p.playing || a.cur() != p || !s.vp.Playing() || refreshes.Load() != 1 || streams.Load() != 1 {
		t.Fatal("featured live card did not open its preview")
	}
	if !tt.HasText("直播预览 · 256 人在看") || !tt.HasText("暂停") {
		t.Fatalf("preview hint or pause missing: %v", tt.Texts())
	}
	if tt.HasText("进入直播间") {
		t.Fatalf("preview still showed the room-entry button: %v", tt.Texts())
	}
}
