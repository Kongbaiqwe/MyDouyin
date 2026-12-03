package app

import (
	"context"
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

	if err := tt.Click("第三部"); err != nil {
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
