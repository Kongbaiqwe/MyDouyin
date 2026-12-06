package app

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"douyin/internal/hg"
	"github.com/egoist/mygo/ui"
)

func TestHGViewingSeasonErrorAfterAutoplayOff(t *testing.T) {
	releaseSeason := make(chan struct{})
	seasonErr := errors.New("season request failed")
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "first"}}}, nil
		},
		episodesFn: func(context.Context, string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: "first-1", Index: 1}}, nil
		},
		seasonsFn: func(ctx context.Context, _ string) ([]hg.Season, error) {
			select {
			case <-releaseSeason:
				return nil, seasonErr
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.ensureHG()
	a.hgEnsureFeed("channel")
	hgFeedWait(t, a, func() bool { return a.hg.player.pl.vp != nil })
	hp := a.hg.player
	a.hgEnterViewing(hp)
	hp.pl.vp.(*fakeHGVideoPlayer).setErr(io.EOF)
	a.hgTick(hp, time.Minute, time.Minute)
	hgFeedWait(t, a, func() bool { return hp.seasonAdvance && hp.seasonsLoading })
	prefs := hg.DefaultFeedPreferences()
	prefs.AutoPlay = false
	if err := hg.WriteFeedPreferences(a.hgDir(), prefs); err != nil {
		t.Fatal(err)
	}
	close(releaseSeason)
	hgFeedWait(t, a, func() bool { return !hp.seasonsLoading })
	t.Logf("season failure: stopped=%v errKind=%d retryable=%v seasonAdvance=%v finished=%v paused=%v",
		hp.feed.stopped, hp.errInfo.Kind, hp.errInfo.Retryable, hp.seasonAdvance, hp.finished, hp.paused)
	if !hp.feed.stopped || hp.errInfo.Kind != hg.ErrKindOther || !hp.errInfo.Retryable ||
		!hp.seasonAdvance || !hp.finished || !hp.paused {
		t.Fatal("season failure did not surface immediately on the finished episode")
	}
}

func TestHGViewingNextButtonContinuesAfterEmptyFailureCap(t *testing.T) {
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "first"}, {ID: "empty"}, {ID: "next"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			if id == "empty" {
				return nil, nil
			}
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.ensureHG()
	a.hgEnsureFeed("channel")
	hgFeedWait(t, a, func() bool { return a.hg.player.pl.vp != nil })
	hp := a.hg.player
	a.hgEnterViewing(hp)
	hp.feed.failures = hgFeedMaxFailures - 1
	hp.pl.vp.(*fakeHGVideoPlayer).setErr(io.EOF)
	a.hgTick(hp, time.Minute, time.Minute)
	hgFeedWait(t, a, func() bool { return a.hg.player.series.ID == "empty" && hp.feed.stopped })
	t.Logf("at cap: index=%d failures=%d episodes=%d", hp.feed.index, hp.feed.failures, len(a.hg.player.episodes))
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Grow(1).Children(func() { a.hgControls(c, a.hg.player, 0, 0, 1100) })
	}, 1100, 760)
	tt.Frame()
	if err := tt.Click("下一集"); err != nil {
		t.Fatal(err)
	}
	if hp.feed.stopped {
		t.Fatal("next-episode button did not continue from the stopped feed")
	}
	hgFeedWait(t, a, func() bool { return a.hg.player.series.ID == "next" && a.hg.player.pl.vp != nil })
	t.Logf("after click: index=%d failures=%d stopped=%v", hp.feed.index, hp.feed.failures, hp.feed.stopped)
}

func TestHGViewingManualSeasonKeepsUnavailableError(t *testing.T) {
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "first"}, {ID: "second"}, {ID: "third"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			if id == "second-season" {
				return nil, nil
			}
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
	}, resolveFn: func(ctx context.Context, id string) (hg.Playback, error) {
		if id == "second-1" {
			<-ctx.Done()
			return hg.Playback{}, ctx.Err()
		}
		return hgFeedTestPlayback(ctx, id)
	}}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.ensureHG()
	a.hgEnsureFeed("channel")
	hgFeedWait(t, a, func() bool { return a.hg.player.pl.vp != nil })
	hp := a.hg.player
	a.hgEnterViewing(hp)
	hp.pl.vp.(*fakeHGVideoPlayer).setErr(io.EOF)
	a.hgTick(hp, time.Minute, time.Minute)
	hgFeedWait(t, a, func() bool {
		current := a.hg.player
		return current.series.ID == "second" && len(current.episodes) > 0 && current.loading
	})
	hp = a.hg.player
	if !hp.skipUnavailable {
		t.Fatal("automatic recommendation lost its skip flag before stream resolution")
	}
	a.hgPlayerSwitchSeason(hg.Season{SeriesID: "second-season"}, false)
	hgFeedWait(t, a, func() bool { return hp.feed.stopped || a.hg.player != hp || hp.series.ID != "second-season" })
	t.Logf("after manual season: series=%s index=%d stopped=%v errKind=%d skipUnavailable=%v",
		a.hg.player.series.ID, hp.feed.index, hp.feed.stopped, a.hg.player.errInfo.Kind, hp.skipUnavailable)
	if a.hg.player != hp || hp.series.ID != "second-season" || !hp.feed.stopped ||
		hp.errInfo.Kind != hg.ErrKindContentUnavailable || hp.skipUnavailable {
		t.Fatal("manual season did not retain its unavailable error")
	}
}
