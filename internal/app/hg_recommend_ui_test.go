package app

import (
	"context"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/testutil"
)

func TestHGRecommendationRestoresSnapshotReasons(t *testing.T) {
	const reason = "旧推荐理由"
	const closed = "本地推荐已关闭。可在设置中重新开启。"
	for _, test := range []struct {
		name, strength          string
		recommendOff, showsHint bool
		storedReason            string
	}{
		{"enabled", "light", false, false, reason},
		{"master off", "light", true, true, ""},
		{"strength off", "off", false, true, reason},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc := &playerStubHGService{}
			svc.episodesFn = func(ctx context.Context, _ string) ([]hg.Episode, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			a := newHGFeedTest(t, svc)
			a.cacheDir = testutil.PersistentTempDir(t)
			prefs := hg.DefaultFeedPreferences()
			prefs.Strength, prefs.RecommendOff = test.strength, test.recommendOff
			if err := hg.WriteFeedPreferences(a.hgDir(), prefs); err != nil {
				t.Fatal(err)
			}
			series := hg.Series{ID: "second", Title: "第二部"}
			writeJSONAtomic(filepath.Join(a.cacheDir, "hg-feed-position.json"), hgFeedSnapshot{
				SavedAt: time.Now(), Channel: hgDiscoverChannels[0],
				Items: []hg.Series{{ID: "first"}, series}, Current: series, Index: 1, Shown: 1,
				Seen: map[string]bool{"first": true, series.ID: true}, Cursors: map[string]bool{"": true},
				Reasons: map[string]string{series.ID: reason},
			})
			a.hgEnsureFeed("")
			feed := a.hgActiveFeed()
			if feed.index != 1 || len(feed.items) != 2 || a.hg.player.series.ID != series.ID {
				t.Fatal("snapshot did not restore the queue and current series")
			}
			if got := feed.reasons[series.ID]; got != test.storedReason {
				t.Fatalf("restored reason = %q, want %q", got, test.storedReason)
			}
			a.hg.forYouOpen = true
			tt := ui.NewTester(func(c *ui.Context) { a.hgForYouOverlay(c, a.hg, feed) }, 800, 600)
			tt.Frame()
			if tt.HasText(closed) != test.showsHint || tt.HasText(series.Title+" · "+reason) == test.showsHint {
				t.Fatalf("unexpected recommendation overlay: %q", tt.Texts())
			}
		})
	}
}

func TestHGRecommendationKeysWheelAndEpisodeButtons(t *testing.T) {
	svc := &playerStubHGService{resolveFn: func(_ context.Context, ep string) (hg.Playback, error) {
		return hg.Playback{EpisodeID: ep, Streams: []hg.Stream{{URL: "https://example.invalid/" + ep + ".mp4", Codec: "h264"}}}, nil
	}}
	svc.discoverFn = func(_ context.Context, _, _ string) (hg.Page[hg.Series], error) {
		return hg.Page[hg.Series]{Items: []hg.Series{{ID: "101", Title: "第一部"}, {ID: "102", Title: "第二部"}, {ID: "103", Title: "第三部"}}}, nil
	}
	svc.episodesFn = func(_ context.Context, id string) ([]hg.Episode, error) {
		return []hg.Episode{{ID: id + "-1", Index: 1}, {ID: id + "-2", Index: 2}}, nil
	}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, 90*time.Second)
	a.switchMode(modeHongguo)
	t.Cleanup(a.hgClose)
	tt.Frame()
	ready := func(id string, ep int) {
		t.Helper()
		waitUntil(t, a, tt, id, func() bool {
			hp := a.hg.player
			return hp != nil && hp.series.ID == id && hp.epIdx == ep && hp.pl.vp != nil
		})
	}
	ready("101", 0)
	if err := tt.Click("下一集"); err != nil {
		t.Fatal(err)
	}
	ready("101", 1)
	tt.Key(0, ui.KeyDown)
	ready("102", 0)
	a.hgActiveFeed().lastNav = time.Time{}
	// Scroll in the video area, not the horizontal channel picker or dock.
	tt.Wheel(420, 380, 0, 40)
	ready("103", 0)

	if err := tt.Click("看完整"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.hg.top().kind != hgPageDetail || a.hgActiveFeed() != nil || a.hg.parkedFeed == nil {
		t.Fatal("detail did not suspend the active feed")
	}
	tt.Key(0, ui.KeyEscape)
	ready("103", 0)
	if len(a.hg.stack) != 1 {
		t.Fatalf("episode/series navigation grew the stack to %d", len(a.hg.stack))
	}
}

func TestHGStageRecommendationSwitchesChannel(t *testing.T) {
	recommend := hgDiscoverChannels[0]
	for _, tc := range []struct {
		channel string
		width   int
	}{
		{"漫剧", 1100},
		{"真人剧", 700},
	} {
		t.Run(tc.channel, func(t *testing.T) {
			svc := &playerStubHGService{resolveFn: func(_ context.Context, ep string) (hg.Playback, error) {
				return hg.Playback{EpisodeID: ep, Streams: []hg.Stream{{URL: "https://example.invalid/video.mp4", Codec: "h264"}}}, nil
			}}
			svc.discoverFn = func(_ context.Context, channel, _ string) (hg.Page[hg.Series], error) {
				return hg.Page[hg.Series]{Items: []hg.Series{{ID: channel, Title: "频道剧集"}}}, nil
			}
			svc.episodesFn = func(_ context.Context, id string) ([]hg.Episode, error) {
				return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
			}
			a, _, _, _ := newHGPlayerTestEnv(t, svc, 90*time.Second)
			a.switchMode(modeHongguo)
			t.Cleanup(a.hgClose)
			a.hgEnsureFeed(tc.channel)
			tt := ui.NewTester(func(c *ui.Context) {
				testViewMu.Lock()
				defer testViewMu.Unlock()
				a.view(c)
			}, tc.width, 760)
			waitUntil(t, a, tt, tc.channel, func() bool {
				f, hp := a.hgActiveFeed(), a.hg.player
				return f != nil && f.channel == tc.channel && hp.series.ID == tc.channel && hp.pl.vp != nil
			})

			row, ok := tt.Access("猜你喜欢")
			if !ok {
				t.Fatal("channel row missing from playback stage")
			}
			for _, el := range tt.AccessAll() {
				r := el.Bounds
				if el.Role == ui.RoleButton && el.Name == recommend && r.W > 0 && r.H > 0 &&
					r.Y == row.Bounds.Y && r.X < row.Bounds.X {
					tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
					tt.Frame()
					if f := a.hgActiveFeed(); f == nil || f.channel != recommend {
						t.Fatal("stage click did not immediately switch to 推荐")
					}
					return
				}
			}
			t.Fatal("推荐 button missing from playback stage channel row")
		})
	}
}

func TestHGViewingInterfaceInputAndExit(t *testing.T) {
	const hint = "滚轮/方向键切换剧集，点左上角退出可换剧"
	const exit = "退出观看，返回推荐"
	svc := &playerStubHGService{resolveFn: hgFeedTestPlayback}
	svc.discoverFn = func(context.Context, string, string) (hg.Page[hg.Series], error) {
		return hg.Page[hg.Series]{Items: []hg.Series{{ID: "first"}, {ID: "drama", Title: "测试短剧"}, {ID: "third"}}}, nil
	}
	svc.episodesFn = func(_ context.Context, id string) ([]hg.Episode, error) {
		return []hg.Episode{{ID: id + "-1", Index: 1}, {ID: id + "-2", Index: 2}, {ID: id + "-3", Index: 3}}, nil
	}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.cacheDir = t.TempDir()
	a.switchMode(modeHongguo)
	t.Cleanup(a.hgClose)
	tt.Frame()
	ready := func(id string, ep int, viewing bool) {
		t.Helper()
		waitUntil(t, a, tt, id, func() bool {
			hp := a.hg.player
			return hp != nil && hp.series.ID == id && hp.epIdx == ep && hp.pl.vp != nil && hp.viewing == viewing
		})
	}
	ready("first", 0, false)
	tt.Key(0, ui.KeyDown)
	ready("drama", 0, false)
	hp := a.hg.player
	feed := hp.feed
	tt.Key(0, ui.KeyEnter)
	ready("drama", 0, true)
	if !a.hgViewingHintSeen || !tt.HasText(hint) {
		t.Fatalf("missing first-time hint: %q", tt.Texts())
	}
	var restarted app
	restarted.loadSettings(a.settingsFile)
	if !restarted.hgViewingHintSeen {
		t.Fatal("viewing hint was not persisted")
	}
	slides := a.slides
	tt.Key(0, ui.KeyUp)
	tt.Wheel(420, 380, 0, -40)
	if a.hg.player != hp || hp.epIdx != 0 || feed.index != 1 || a.slides != slides {
		t.Fatal("up from episode one moved the feed or episode")
	}
	tt.Key(0, ui.KeyDown)
	ready("drama", 1, true)
	hp.lastNav = time.Time{}
	tt.Wheel(420, 380, 0, -40)
	ready("drama", 0, true)
	hp.lastNav = time.Time{}
	tt.Wheel(420, 380, 0, 40)
	ready("drama", 1, true)
	if a.hg.player != hp || feed.index != 1 {
		t.Fatal("episode navigation replaced the recommendation slot")
	}

	tt.Move(420, 380)
	tt.Frame()
	if _, ok := tt.Find(exit); !ok {
		t.Fatal("hover did not reveal exit")
	}
	tt.Advance(hgHUDIdle + time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find(exit); ok {
		t.Fatal("exit stayed visible after HUD timeout")
	}
	tt.Move(425, 380)
	tt.Frame()
	if err := tt.Click(exit); err != nil {
		t.Fatal(err)
	}
	ready("drama", 1, false)
	assertPosition := func() {
		t.Helper()
		saved := a.hgLoadFeedSnapshot(feed.channel)
		if a.hg.player != hp || a.hgActiveFeed() != feed || feed.index != 1 || saved.Index != 1 || saved.Current.ID != "drama" {
			t.Fatalf("exit lost recommendation position: index=%d saved=%d/%s", feed.index, saved.Index, saved.Current.ID)
		}
	}
	assertPosition()
	tt.Advance(10 * time.Second)
	tt.Key(0, ui.KeyEnter)
	ready("drama", 1, true)
	if tt.HasText(hint) {
		t.Fatal("viewing hint was shown again")
	}
	tt.Key(0, ui.KeyEscape)
	ready("drama", 1, false)
	assertPosition()

	a.hg.forYouOpen = true
	hp.pl.vp.(*fakeHGVideoPlayer).setErr(io.EOF)
	tt.Frame()
	ready("drama", 2, true)
	if a.hg.forYouOpen {
		t.Fatal("automatic entry left the recommendation overlay blocking viewing shortcuts")
	}
}

func TestHGViewingCompletesWhenSeekingToEnd(t *testing.T) {
	for _, method := range []string{"fast forward", "drag while paused"} {
		t.Run(method, func(t *testing.T) {
			svc := &playerStubHGService{resolveFn: hgFeedTestPlayback}
			svc.discoverFn = func(context.Context, string, string) (hg.Page[hg.Series], error) {
				return hg.Page[hg.Series]{Items: []hg.Series{{ID: "drama"}}}, nil
			}
			svc.episodesFn = func(context.Context, string) ([]hg.Episode, error) {
				return []hg.Episode{{ID: "first", Index: 1}, {ID: "second", Index: 2}}, nil
			}
			a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
			a.switchMode(modeHongguo)
			t.Cleanup(a.hgClose)
			tt.Frame()
			waitUntil(t, a, tt, "first episode", func() bool { return a.hg.player != nil && a.hg.player.pl.vp != nil })
			hp := a.hg.player
			if method == "fast forward" {
				hp.pl.vp.(*fakeHGVideoPlayer).setPos(58 * time.Second)
				tt.Key(0, ui.KeyRight)
			} else {
				a.hgTogglePlay()
				tt.Move(420, 380)
				tt.Frame()
				bar, ok := tt.Find("进度")
				if !ok {
					t.Fatal("missing progress bar")
				}
				y := bar.Y + bar.H/2
				tt.Press(bar.X+bar.W/2, y)
				tt.Move(bar.X+bar.W+1, y)
				tt.Release(bar.X+bar.W+1, y)
			}
			waitUntil(t, a, tt, "second episode in viewing mode", func() bool {
				return a.hg.player == hp && hp.viewing && hp.epIdx == 1 && hp.pl.vp != nil && !hp.paused
			})
		})
	}
}
