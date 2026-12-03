package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

func TestHGFeedSwipesDramas(t *testing.T) {
	svc := &stubHGService{
		discoverFn: func(_ context.Context, channel, _ string) (hg.Page[hg.Series], error) {
			if channel != "推荐" {
				return hg.Page[hg.Series]{}, nil
			}
			return hg.Page[hg.Series]{Items: []hg.Series{
				{ID: "s1", Title: "逆袭龙王"}, {ID: "s2", Title: "太奶奶驾到"}, {ID: "s3", Title: "闪婚总裁"},
			}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}, {ID: id + "-2", Index: 2}}, nil
		},
	}
	a, tt := newHGTestApp(t, svc)
	a.switchMode(modeHongguo)
	a.hgSelectRoot(hgRootRank)
	tt.Frame()
	if err := tt.Click("刷剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	playing := func() string {
		if hp := a.hg.player; hp != nil && hp.shuffle && hp.feed == nil && a.hgPlaying() && len(hp.episodes) > 0 {
			return hp.series.ID
		}
		return ""
	}
	waitUntil(t, a, tt, "a drama playing in 刷剧", func() bool { return playing() != "" })
	first := playing()
	if !tt.HasText("滚动或 ↑↓ 换一部") {
		t.Fatalf("刷剧 does not say how to move on: %q", tt.Texts())
	}
	a.hgStepEpisode(1)
	if playing() != first || a.hg.player.epIdx != 1 {
		t.Fatal("next episode should stay in the current drama")
	}

	tt.Key(0, ui.KeyDown)
	tt.Frame()
	waitUntil(t, a, tt, "another drama after ↓", func() bool { return playing() != "" && playing() != first })
	if a.hg.player.epIdx != 0 {
		t.Fatalf("↓ started at episode index %d; want 0", a.hg.player.epIdx)
	}

	a.hg.feedNav = a.hg.feedNav.Add(-time.Second)
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	waitUntil(t, a, tt, "the drama before after ↑", func() bool { return playing() == first })

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.hg.root != hgRootRank || a.hg.top() != nil || a.hg.player != nil {
		t.Fatalf("Back from 刷剧: root %v, page %+v", a.hg.root, a.hg.top())
	}
}
