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
			return hg.Page[hg.Series]{Items: []hg.Series{
				{ID: channel + "-1", Title: channel + "一"}, {ID: channel + "-2", Title: channel + "二"},
			}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}, {ID: id + "-2", Index: 2}}, nil
		},
	}
	a, tt := newHGTestApp(t, svc)
	a.switchMode(modeHongguo)
	a.hgFeedScope = "漫剧"
	a.hgSelectRoot(hgRootRank)
	tt.Frame()
	if err := tt.Click("刷剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	playing := func() string {
		if hp := a.hg.player; hp != nil && hp.feed != nil && hp.feed.channel == "漫剧" && a.hgPlaying() && len(hp.episodes) > 0 {
			return hp.series.ID
		}
		return ""
	}
	waitUntil(t, a, tt, "a drama playing in 刷剧", func() bool { return playing() != "" })
	first := playing()
	if !tt.HasText("滚轮 / ↑ ↓ 切剧") {
		t.Fatalf("刷剧 does not say how to move on: %q", tt.Texts())
	}
	if hp := a.hg.player; hp.drawerOpen || !hp.drawerInit {
		t.Fatalf("wide 刷剧 player started with drawer open=%v initialized=%v", hp.drawerOpen, hp.drawerInit)
	}
	a.hgStepEpisode(1)
	if playing() != first || a.hg.player.epIdx != 1 {
		t.Fatal("next episode should stay in the current drama")
	}

	a.theater = true
	a.hg.player.drawerOpen = false
	a.hgActiveFeed().lastNav = time.Time{}
	a.hgNavigatePlayer(1)
	waitUntil(t, a, tt, "another drama after ↓", func() bool { return playing() != "" && playing() != first })
	if !a.theater || a.hg.player.epIdx != 0 || a.hg.player.drawerOpen || !a.hg.player.drawerInit {
		t.Fatalf("changing drama lost full screen or reopened the drawer: theater=%v index=%d drawer=%v/%v",
			a.theater, a.hg.player.epIdx, a.hg.player.drawerOpen, a.hg.player.drawerInit)
	}

	a.hgActiveFeed().lastNav = time.Time{}
	a.hgNavigatePlayer(-1)
	waitUntil(t, a, tt, "the drama before after ↑", func() bool { return playing() == first })

	a.theater = false
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.hg.root != hgRootRank || a.hg.top() != nil || a.hg.player != nil {
		t.Fatalf("Back from 刷剧: root %v, page %+v", a.hg.root, a.hg.top())
	}
}
