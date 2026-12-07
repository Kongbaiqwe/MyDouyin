package app

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/egoist/mygo/ui"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/testutil"
	"github.com/beilunyang/openhongguo/sdk"
)

func newHGFeedTest(t *testing.T, svc *playerStubHGService) *app {
	t.Helper()
	a := &app{hg: &hgApp{svc: svc}, posted: make(chan func(), 128), settingsFile: filepath.Join(testutil.PersistentTempDir(t), "settings.json"), dmOff: true}
	t.Cleanup(a.hgStopPlayer)
	return a
}

func hgFeedWait(t *testing.T, a *app, done func() bool) {
	t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for !done() {
		select {
		case apply := <-a.posted:
			apply()
		case <-timer.C:
			t.Fatal("timed out waiting for feed state")
		}
	}
}

func TestHGFeedScopeDefaultsButExplicitChannelWins(t *testing.T) {
	a := newHGFeedTest(t, &playerStubHGService{})
	a.hgFeedScope = "漫剧"
	a.hgStartFeed("真人剧", false)
	if feed := a.hgActiveFeed(); feed == nil || feed.channel != "真人剧" {
		t.Fatalf("explicit channel was replaced by scope: %+v", feed)
	}
	a.hgStartFeed("", false)
	if feed := a.hgActiveFeed(); feed == nil || feed.channel != "漫剧" {
		t.Fatalf("empty channel did not use scope: %+v", feed)
	}
	a.saveSettings()
	loaded := &app{}
	loaded.loadSettings(a.settingsFile)
	if loaded.hgFeedScope != "漫剧" {
		t.Fatalf("restored scope = %q", loaded.hgFeedScope)
	}
}

func TestHGFeedAllScopeRebuildsIgnoringOldChannelSnapshot(t *testing.T) {
	svc := &playerStubHGService{
		stubHGService: stubHGService{
			discoverFn: func(_ context.Context, channel, _ string) (hg.Page[hg.Series], error) {
				if channel != "推荐" {
					return hg.Page[hg.Series]{}, nil
				}
				return hg.Page[hg.Series]{Items: []hg.Series{{ID: "all-new", Title: "全部新剧"}}}, nil
			},
			episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
				return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
			},
		},
		resolveFn: hgFeedTestPlayback,
	}
	a := newHGFeedTest(t, svc)
	a.cacheDir = testutil.PersistentTempDir(t)
	old := hg.Series{ID: "manju-old", Title: "旧漫剧"}
	writeJSONAtomic(filepath.Join(a.cacheDir, "hg-feed-position.json"), hgFeedSnapshot{
		SavedAt: time.Now(), Channel: "漫剧", Items: []hg.Series{old}, Current: old, Index: 0, Shown: 0,
		Seen: map[string]bool{old.ID: true}, Cursors: map[string]bool{"": true}, Reasons: map[string]string{},
	})

	a.hgFeedScope = "漫剧"
	a.hgStartFeed("", false)
	oldFeed := a.hgActiveFeed()
	if oldFeed == nil || oldFeed.channel != "漫剧" || a.hg.player.series.ID != old.ID {
		t.Fatal("the 漫剧 snapshot did not restore before switching to 全部")
	}
	a.hgSetFeedScope("")
	hgFeedWait(t, a, func() bool {
		active := a.hgActiveFeed()
		return active != nil && active != oldFeed && active.channel == "推荐" &&
			a.hg.player != nil && a.hg.player.series.ID == "all-new"
	})
	active := a.hgActiveFeed()
	if oldFeed.ctx.Err() != context.Canceled || active == oldFeed || slices.Contains(hgFeedIDs(active.items), "manju-old") {
		t.Fatal("switching to 全部 kept the old channel snapshot and queue")
	}
}

func TestHGFeedScopeChangeWhileDetailRebuildsOnReturn(t *testing.T) {
	svc := &playerStubHGService{
		stubHGService: stubHGService{
			discoverFn: func(_ context.Context, channel, _ string) (hg.Page[hg.Series], error) {
				switch channel {
				case "漫剧":
					return hg.Page[hg.Series]{Items: []hg.Series{{ID: "manju-1"}, {ID: "manju-2"}}}, nil
				case "推荐":
					return hg.Page[hg.Series]{Items: []hg.Series{{ID: "all-new"}}}, nil
				default:
					return hg.Page[hg.Series]{}, nil
				}
			},
			episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
				return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
			},
		},
		resolveFn: hgFeedTestPlayback,
	}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.hgFeedScope = "漫剧"
	a.hgStartFeed("漫剧", true)
	hgFeedWait(t, a, func() bool {
		return a.hg.player != nil && a.hg.player.series.ID == "manju-1" && a.hg.player.pl.vp != nil
	})
	oldFeed := a.hgActiveFeed()
	oldCtx := oldFeed.ctx
	a.hgOpenDetail(hg.Series{ID: "detail"})
	if a.hg.parkedFeed == nil || a.hgActiveFeed() != nil {
		t.Fatal("detail did not park the recommendation feed")
	}

	a.hgSetFeedScope("")
	if !a.hg.feedScopeDirty {
		t.Fatal("scope change behind the detail page was not recorded")
	}
	a.hgPop()
	a.hgResumeRecommendation()
	hgFeedWait(t, a, func() bool {
		return a.hgActiveFeed() == oldFeed && oldFeed.channel == "推荐" &&
			a.hg.player != nil && a.hg.player.series.ID == "all-new"
	})
	if oldCtx.Err() != context.Canceled || slices.Contains(hgFeedIDs(oldFeed.items), "manju-1") {
		t.Fatal("returning from detail restored the old channel and queue")
	}
}

func TestHGFeedRestoresPositionThenRefreshesFromEmptyCursor(t *testing.T) {
	channel := hgDiscoverChannels[0]
	cursors := make(chan string, 8)
	type discoverResult struct {
		items []hg.Series
		err   error
	}
	refreshResults := make(chan discoverResult, 1)
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(ctx context.Context, _, cursor string) (hg.Page[hg.Series], error) {
			cursors <- cursor
			if cursor == "next" {
				return hg.Page[hg.Series]{Items: []hg.Series{{ID: "third"}, {ID: "fourth"}}}, nil
			}
			select {
			case result := <-refreshResults:
				return hg.Page[hg.Series]{Items: result.items}, result.err
			case <-ctx.Done():
				return hg.Page[hg.Series]{}, ctx.Err()
			}
		},
		episodesFn: func(ctx context.Context, _ string) ([]hg.Episode, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}}
	a := newHGFeedTest(t, svc)
	a.cacheDir = testutil.PersistentTempDir(t)
	a.hg.root = hgRootDiscover
	a.hg.discoverList(channel).appendUnique([]hg.Series{{ID: "cached-head"}})
	path := filepath.Join(a.cacheDir, "hg-feed-position.json")
	saved := hgFeedSnapshot{
		SavedAt: time.Now(), Channel: channel, Cursor: "next", HasMore: true,
		Items: []hg.Series{{ID: "first"}, {ID: "second"}, {ID: "third"}},
		Index: 1, Shown: 1, Current: hg.Series{ID: "second-season"},
		Seen:    map[string]bool{"first": true, "second": true, "second-season": true, "third": true},
		Cursors: map[string]bool{"": true, "next": true}, Reasons: map[string]string{},
	}
	writeJSONAtomic(path, saved)
	a.hgEnsureFeed("")
	f := a.hgActiveFeed()
	if f.index != 1 || a.hg.player.series.ID != "second-season" || !f.loading {
		t.Fatalf("restore: index=%d series=%q loading=%v", f.index, a.hg.player.series.ID, f.loading)
	}
	select {
	case cursor := <-cursors:
		if cursor != "next" {
			t.Fatalf("initial restore used cursor %q", cursor)
		}
	case <-time.After(time.Second):
		t.Fatal("initial restore did not fetch its continuation")
	}
	a.hgSelectRoot(hgRootTrack)
	a.hgSelectRoot(hgRootDiscover)
	a.hgEnsureFeed("")
	f = a.hgActiveFeed()
	if f.index != 1 || a.hg.player.series.ID != "second-season" || !f.loading {
		t.Fatal("returning from another root lost the position")
	}
	a.hgStepSeries(1)
	if a.hg.player.series.ID != "third" {
		t.Fatal("the queued next item should play during pagination")
	}
	f.lastNav = time.Time{}
	a.hgStepSeries(1)
	hgFeedWait(t, a, func() bool { return a.hg.player.series.ID == "fourth" })
	if got := hgFeedIDs(f.items); !slices.Equal(got, []string{"first", "second", "third", "fourth"}) {
		t.Fatalf("continuation queue=%v", got)
	}
	if cursor := <-cursors; cursor != "next" {
		t.Fatalf("continuation used cursor %q", cursor)
	}
	oldPlayer := a.hg.player
	oldPlayerCtx := oldPlayer.seriesCtx
	oldIndex := f.index
	oldQueue := hgFeedIDs(f.items)
	assertRetained := func() {
		t.Helper()
		if a.hgActiveFeed() != f || f.ctx.Err() != nil || f.index != oldIndex || !slices.Equal(hgFeedIDs(f.items), oldQueue) ||
			a.hg.player != oldPlayer || oldPlayerCtx.Err() != nil || oldPlayer.series.ID != "fourth" {
			t.Fatal("refresh should retain the current player and queue until a different series is available")
		}
	}
	startRefresh := func() {
		t.Helper()
		a.hgRefreshRecommendation()
		select {
		case cursor := <-cursors:
			if cursor != "" {
				t.Fatalf("refresh cursor = %q", cursor)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("refresh request did not start")
		}
		if f.refresh == nil || !f.refresh.loading {
			t.Fatal("refresh should stay pending while Discover is blocked")
		}
		assertRetained()
	}
	for _, result := range []discoverResult{
		{items: []hg.Series{{ID: "fourth"}}},
		{err: errors.New("Discover failed")},
	} {
		startRefresh()
		refreshResults <- result
		hgFeedWait(t, a, func() bool { return f.refresh == nil })
		assertRetained()
	}
	startRefresh()
	refreshResults <- discoverResult{items: []hg.Series{{ID: "fourth"}, {ID: "fresh"}}}
	hgFeedWait(t, a, func() bool { return f.refresh == nil })
	fresh := a.hgActiveFeed()
	if fresh == f || f.ctx.Err() == nil || oldPlayerCtx.Err() == nil || fresh.index != 0 || !slices.Equal(hgFeedIDs(fresh.items), []string{"fresh"}) ||
		a.hg.player == oldPlayer || a.hg.player.series.ID != "fresh" || !a.hg.player.listLoading {
		t.Fatal("a different candidate should replace the old queue and start loading its episodes")
	}
	reopened := newHGFeedTest(t, svc)
	reopened.cacheDir = a.cacheDir
	reopened.hgEnsureFeed("")
	if reopened.hg.player.series.ID != "fresh" || reopened.hgActiveFeed().loading {
		t.Fatal("a fresh app should restore the replacement queue without Discover")
	}
	saved.SavedAt = time.Now().Add(-fastCacheTTL - time.Minute)
	writeJSONAtomic(path, saved)
	if expired := reopened.hgLoadFeedSnapshot(""); len(expired.Items) != 0 {
		t.Fatal("expired queue was accepted")
	}
}

func TestHGFeedPaginationRejectsLateChannelAndDeduplicates(t *testing.T) {
	oldStarted := make(chan context.Context, 1)
	releaseOld := make(chan struct{})
	t.Cleanup(func() { close(releaseOld) })
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(ctx context.Context, channel, cursor string) (hg.Page[hg.Series], error) {
			if channel == "old" {
				oldStarted <- ctx
				<-releaseOld
				return hg.Page[hg.Series]{Items: []hg.Series{{ID: "late"}}}, nil
			}
			if cursor == "" {
				return hg.Page[hg.Series]{Items: []hg.Series{{ID: "first"}, {ID: "first"}}, Cursor: "opaque", HasMore: true}, nil
			}
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "first"}, {ID: "second"}}, Cursor: "opaque", HasMore: true}, nil
		},
		episodesFn: func(ctx context.Context, _ string) ([]hg.Episode, error) { <-ctx.Done(); return nil, ctx.Err() },
	}}
	a := newHGFeedTest(t, svc)
	a.hgEnsureFeed("old")
	var oldCtx context.Context
	select {
	case oldCtx = <-oldStarted:
	case <-time.After(time.Second):
		t.Fatal("old request did not start")
	}
	old := a.hgActiveFeed()
	a.hgEnsureFeed("new")
	f := a.hgActiveFeed()
	if oldCtx.Err() != context.Canceled || f.page != old.page || f.generation == old.generation || len(a.hg.stack) != 1 {
		t.Fatal("channel change must cancel the old generation and keep the page")
	}
	hgFeedWait(t, a, func() bool { return !f.loading && !f.hasMore && !a.hg.player.seasonsLoading })
	if len(f.items) != 2 || f.items[0].ID != "first" || f.items[1].ID != "second" {
		t.Fatalf("unexpected queue: %+v", f.items)
	}
	releaseOld <- struct{}{}
	select {
	case apply := <-a.posted:
		apply()
	case <-time.After(time.Second):
		t.Fatal("late callback did not reach the queue")
	}
	if a.hgActiveFeed() != f || len(f.items) != 2 || a.hg.player.series.ID != "first" {
		t.Fatal("late page changed the active channel")
	}
}

func TestHGFeedDuplicatePagesHaveBoundedChase(t *testing.T) {
	const cursors = "abcd"
	calls := 0
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(_ context.Context, _, _ string) (hg.Page[hg.Series], error) {
			calls++
			return hg.Page[hg.Series]{Cursor: cursors[calls-1 : calls], HasMore: true}, nil
		},
	}}
	a := newHGFeedTest(t, svc)
	a.hgEnsureFeed("channel")
	f := a.hgActiveFeed()
	hgFeedWait(t, a, func() bool { return f.err.Kind != hg.ErrKindNone })
	if f.loading || !f.err.Retryable || calls != hgFeedMaxEmpty {
		t.Fatalf("empty page chase: %d calls, error %+v", calls, f.err)
	}
}

func TestHGFeedPaginationKeepsUnshownSeries(t *testing.T) {
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(_ context.Context, _, cursor string) (hg.Page[hg.Series], error) {
			if cursor == "" {
				return hg.Page[hg.Series]{Items: []hg.Series{{ID: "first"}, {ID: "queued"}}, Cursor: "next", HasMore: true}, nil
			}
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "queued"}, {ID: "new"}}}, nil
		},
		episodesFn: func(ctx context.Context, _ string) ([]hg.Episode, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}}
	a := newHGFeedTest(t, svc)
	a.hgEnsureFeed("channel")
	f := a.hgActiveFeed()
	hgFeedWait(t, a, func() bool { return !f.loading && !f.hasMore })
	if got := hgFeedIDs(f.items); !slices.Equal(got, []string{"first", "queued", "new"}) {
		t.Fatalf("unexpected queue after pagination: %v", got)
	}
}

func TestHGFeedForegroundSkipsContentAndStopsForGlobalFailure(t *testing.T) {
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "empty"}, {ID: "cancel"}, {ID: "no-source"}, {ID: "limited"}, {ID: "untouched"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			switch id {
			case "empty":
				return nil, nil
			case "cancel":
				return nil, context.Canceled
			}
			return []hg.Episode{{ID: id, Index: 1}}, nil
		},
	}, resolveFn: func(_ context.Context, id string) (hg.Playback, error) {
		if id == "limited" {
			return hg.Playback{}, sdk.ErrRateLimited
		}
		return hg.Playback{}, nil
	}}
	a := newHGFeedTest(t, svc)
	a.hgEnsureFeed("channel")
	f := a.hgActiveFeed()
	hgFeedWait(t, a, func() bool { return f.index == 1 && !a.hg.player.listLoading })
	if f.failures != 1 {
		t.Fatalf("cancellation affected failed count: %d", f.failures)
	}
	a.hgStepSeries(1)
	hgFeedWait(t, a, func() bool { return f.stopped })
	if f.index != 3 || a.hg.player.errInfo.Kind != hg.ErrKindRateLimited || f.advance {
		t.Fatalf("global error advanced unexpectedly: index=%d, error=%+v", f.index, a.hg.player.errInfo)
	}
}

func TestHGFeedEOFContinuesOnceThenStartsNextSeasonAtZero(t *testing.T) {
	for _, name := range []string{"automatic", "manual"} {
		t.Run(name, func(t *testing.T) { testHGViewingSeasonChain(t, name == "manual") })
	}
}

func TestHGFeedFinalSeasonSkipsUnavailableRecommendation(t *testing.T) {
	for _, entry := range []string{"EOF", "down"} {
		t.Run(entry, func(t *testing.T) { testHGFeedUnavailableRecommendation(t, entry) })
	}
}

func testHGFeedUnavailableRecommendation(t *testing.T, entry string) {
	t.Helper()
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "final"}, {ID: "empty"}, {ID: "next"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			if id == "empty" {
				return nil, nil
			}
			return []hg.Episode{{ID: id + "-1", Index: 1}, {ID: id + "-2", Index: 2}}, nil
		},
		seasonsFn: func(_ context.Context, id string) ([]hg.Season, error) {
			return []hg.Season{{SeriesID: id, Current: true}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.ensureHG()
	a.hgEnsureFeed("channel")
	hgFeedWait(t, a, func() bool { return a.hg.player.pl.vp != nil })
	hp := a.hg.player
	a.hgEnterViewing(hp)
	hp.lastNav = time.Time{}
	a.hgNavigatePlayer(1)
	hgFeedWait(t, a, func() bool { return hp.epIdx == 1 && hp.pl.vp != nil })
	hp.lastNav = time.Time{}
	if entry == "EOF" {
		hp.pl.vp.(*fakeHGVideoPlayer).setErr(io.EOF)
		a.hgTick(hp, time.Minute, time.Minute)
	} else {
		a.hgNavigatePlayer(1)
		if a.hg.player != hp || hp.series.ID != "final" || hp.epIdx != 1 || hp.feed.advance {
			t.Fatal("Down at the last episode changed series")
		}
		return
	}
	hgFeedWait(t, a, func() bool { return a.hg.player.series.ID == "next" && a.hg.player.pl.vp != nil })
	if !a.hg.player.viewing || a.hgActiveFeed().index != 2 {
		t.Fatalf("final-season chain did not skip empty recommendation: viewing=%v index=%d series=%s", a.hg.player.viewing, a.hgActiveFeed().index, a.hg.player.series.ID)
	}
}

func TestHGFeedAutoplayOffDuringSeasonLoadStopsCurrentEpisode(t *testing.T) {
	seasonStarted := make(chan struct{})
	releaseSeason := make(chan struct{})
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "season-one"}}}, nil
		},
		episodesFn: func(_ context.Context, _ string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: "ep-1", Index: 1}}, nil
		},
		seasonsFn: func(ctx context.Context, _ string) ([]hg.Season, error) {
			close(seasonStarted)
			select {
			case <-releaseSeason:
				return []hg.Season{{SeriesID: "season-one", Current: true}, {SeriesID: "season-two"}}, nil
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
	select {
	case <-seasonStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("season request did not start")
	}
	hp.viewing = true
	hp.pl.vp.(*fakeHGVideoPlayer).setErr(io.EOF)
	a.hgTick(hp, time.Minute, time.Minute)
	hgFeedWait(t, a, func() bool { return hp.seasonAdvance })
	prefs := hg.DefaultFeedPreferences()
	prefs.AutoPlay = false
	if err := hg.WriteFeedPreferences(a.hgDir(), prefs); err != nil {
		t.Fatal(err)
	}
	close(releaseSeason)
	hgFeedWait(t, a, func() bool { return !hp.seasonsLoading })
	if hp.series.ID != "season-one" || hp.seasonAdvance || !hp.finished || !hp.paused {
		t.Fatalf("autoplay change was ignored: series=%s seasonAdvance=%v finished=%v paused=%v", hp.series.ID, hp.seasonAdvance, hp.finished, hp.paused)
	}
	hp.lastNav = time.Time{}
	a.hgNextSeason(hp)
	hgFeedWait(t, a, func() bool { return hp.series.ID == "season-two" && hp.pl.vp != nil })
}

func testHGViewingSeasonChain(t *testing.T, manual bool) {
	t.Helper()
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "season-one"}, {ID: "earlier-season"}, {ID: "another"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}, {ID: id + "-2", Index: 2}}, nil
		},
		seasonsFn: func(context.Context, string) ([]hg.Season, error) {
			return []hg.Season{{SeriesID: "earlier-season"}, {SeriesID: "season-one", Current: true}, {SeriesID: "season-two"}, {SeriesID: "upcoming", ReleaseStatus: hg.ReleaseUpcoming}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, opened, mu := newHGPlayerTestEnv(t, svc, time.Minute)
	a.ensureHG()
	t.Cleanup(a.hgStopPlayer)
	if err := a.hg.hist.RecordProgress(hg.Series{ID: "season-two"}, hg.Episode{ID: "season-two-2", Index: 2}, 20*time.Second); err != nil {
		t.Fatal(err)
	}
	a.hgEnsureFeed("channel")
	hgFeedWait(t, a, func() bool { return a.hg.player.pl.vp != nil })
	hp := a.hg.player
	if manual {
		a.hgEnterViewing(hp)
	}
	advance := func() {
		if manual {
			hp.lastNav = time.Time{}
			a.hgNavigatePlayer(1)
			return
		}
		hp.pl.vp.(*fakeHGVideoPlayer).setErr(io.EOF)
		a.hgTick(hp, time.Minute, time.Minute)
		a.hgTick(hp, time.Minute, time.Minute)
	}
	for expected := range 2 {
		if manual && expected == 1 {
			advance()
			if hp.series.ID != "season-one" || hp.epIdx != 1 || hp.seasonAdvance {
				t.Fatal("Down at the last episode changed season")
			}
			return
		}
		advance()
		hgFeedWait(t, a, func() bool {
			return hp.viewing && hp.pl.vp != nil && ((expected == 0 && hp.epIdx == 1) || (expected == 1 && hp.series.ID == "season-two"))
		})
	}
	mu.Lock()
	opens := len(*opened)
	mu.Unlock()
	if opens != 3 || hp.epIdx != 0 || hp.resume != 0 || len(a.hg.stack) != 1 {
		t.Fatalf("unexpected EOF sequence: opens=%d, season=%s index=%d resume=%s", opens, hp.series.ID, hp.epIdx, hp.resume)
	}
	advance()
	hgFeedWait(t, a, func() bool { return hp.epIdx == 1 && hp.pl.vp != nil })
	advance()
	hgFeedWait(t, a, func() bool { return a.toast == "下一季尚未上线" })
	if a.hg.player != hp || hp.series.ID != "season-two" || !hp.finished || !hp.paused {
		t.Fatal("an unreleased next season should stop playback")
	}
}

func hgFeedTestPlayback(_ context.Context, id string) (hg.Playback, error) {
	return hg.Playback{EpisodeID: id, ExpiresAt: time.Now().Add(time.Minute), Streams: []hg.Stream{{URL: "https://example.test/" + id, Codec: "h264", Height: 720}}}, nil
}

func TestHGFeedWarmTransfersOnceAndClosesOnExit(t *testing.T) {
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "first"}, {ID: "second"}, {ID: "third"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.ensureHG()
	t.Cleanup(a.hgStopPlayer)
	a.hgEnsureFeed("channel")
	hgFeedWait(t, a, func() bool { return a.hg.player.pl.vp != nil })
	f := a.hgActiveFeed()
	a.hgTick(a.hg.player, 500*time.Millisecond, time.Minute)
	quality := a.hg.player.quality
	hgFeedWait(t, a, func() bool {
		warm := f.warmFor("second", quality)
		return warm != nil && warm.readyPlayback() != nil
	})
	a.hgStepSeries(1)
	hgFeedWait(t, a, func() bool { return a.hg.player.series.ID == "second" && a.hg.player.pl.vp != nil })
	if svc.resolveCount("first-1") != 1 || svc.resolveCount("second-1") != 1 || f.warmFor("second", quality) != nil {
		t.Fatalf("warm entry not consumed once: first=%d second=%d", svc.resolveCount("first-1"), svc.resolveCount("second-1"))
	}
	a.hgTick(a.hg.player, 500*time.Millisecond, time.Minute)
	var third *hgFeedWarm
	hgFeedWait(t, a, func() bool {
		third = f.warmFor("third", quality)
		return third != nil && third.readyPlayback() != nil
	})
	third.expires = time.Now().Add(-time.Second)
	f.lastNav = time.Time{}
	a.hgStepSeries(1)
	hgFeedWait(t, a, func() bool { return a.hg.player.series.ID == "third" && a.hg.player.pl.vp != nil })
	if got := svc.resolveCount("third-1"); got != 2 {
		t.Fatalf("expired candidate resolve count=%d, want cold-start after the preread", got)
	}
	a.hgStopPlayer()
	if len(f.warms) != 0 || f.ctx.Err() != context.Canceled {
		t.Fatal("leaving the feed retained prewarm")
	}
}

func TestHGFeedPersonalizationRespectsBlocksAndShownPrefix(t *testing.T) {
	items := []hg.Series{{ID: "shown", Category: "动作"}, {ID: "base1"}, {ID: "base2"}, {ID: "base3"}, {ID: "base4"},
		{ID: "blocked", Category: "动作", Tags: []string{"战争"}}, {ID: "match", Category: "动作"}}
	signals := hgFeedSignalSnapshot{prefs: hg.FeedPreferences{Strength: "light", Liked: []string{"动作"}, Disliked: []string{"战争"}}}
	if !signals.blocked(items[5]) {
		t.Fatal("disliked tag should take precedence over a liked category")
	}
	reasons := map[string]string{"shown": "old explanation"}
	signals.rank(items[1:], 1, reasons)
	if items[0].ID != "shown" || items[4].ID != "match" || reasons["shown"] != "old explanation" || reasons["match"] != "你喜欢的 动作" || reasons["blocked"] != "" {
		t.Fatalf("unexpected insertion: %+v, reasons %v", items, reasons)
	}
}

func writeHGFeedCache(t *testing.T, a *app, items []hg.Series) {
	t.Helper()
	a.cacheDir = filepath.Dir(a.settingsFile)
	path := a.hgDiscoverCachePath(hgDiscoverChannels[0])
	raw, err := json.Marshal(hgDiscoverSnapshot{SavedAt: time.Now(), Channel: hgDiscoverChannels[0], Items: items})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func hgFeedIDs(items []hg.Series) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

func TestHGFeedSeedsCachedPageBeforeLiveDiscover(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(ctx context.Context, channel, cursor string) (hg.Page[hg.Series], error) {
			select {
			case <-release:
			case <-ctx.Done():
				return hg.Page[hg.Series]{}, ctx.Err()
			}
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "cached-1"}, {ID: "live-2"}, {ID: "live-3"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	writeHGFeedCache(t, a, []hg.Series{{ID: "cached-1"}, {ID: "cached-2"}, {ID: "cached-3"}})
	a.ensureHG()
	t.Cleanup(a.hgStopPlayer)
	a.hgEnsureFeed(hgDiscoverChannels[0])
	hgFeedWait(t, a, func() bool {
		return a.hg.player != nil && a.hg.player.series.ID == "cached-1" && a.hg.player.pl.vp != nil
	})
	f := a.hgActiveFeed()
	if got := hgFeedIDs(f.items); !slices.Equal(got, []string{"cached-1", "cached-2", "cached-3"}) {
		t.Fatalf("cached queue = %v", got)
	}
	unblock()
	hgFeedWait(t, a, func() bool { return slices.Contains(hgFeedIDs(f.items), "live-3") })
	if a.hg.player.series.ID != "cached-1" || f.index != 0 {
		t.Fatalf("live page replaced visible series: %s index=%d", a.hg.player.series.ID, f.index)
	}
	if got := hgFeedIDs(f.items); !slices.Equal(got, []string{"cached-1", "live-2", "live-3"}) {
		t.Fatalf("merged queue = %v", got)
	}
}

func TestHGFeedSkipsBlockedCachedSeries(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(ctx context.Context, channel, cursor string) (hg.Page[hg.Series], error) {
			select {
			case <-release:
			case <-ctx.Done():
				return hg.Page[hg.Series]{}, ctx.Err()
			}
			return hg.Page[hg.Series]{}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	prefs := hg.DefaultFeedPreferences()
	prefs.BlockedSeries = []string{"blocked"}
	if err := hg.WriteFeedPreferences(a.hgDir(), prefs); err != nil {
		t.Fatal(err)
	}
	writeHGFeedCache(t, a, []hg.Series{{ID: "blocked"}, {ID: "ok"}})
	a.ensureHG()
	t.Cleanup(a.hgStopPlayer)
	a.hgEnsureFeed(hgDiscoverChannels[0])
	hgFeedWait(t, a, func() bool {
		return a.hg.player != nil && a.hg.player.series.ID == "ok" && a.hg.player.pl.vp != nil
	})
	f := a.hgActiveFeed()
	if got := hgFeedIDs(f.items); !slices.Equal(got, []string{"ok"}) {
		t.Fatalf("blocked cached series was queued: %v", got)
	}
	unblock()
}

func TestHGFeedEnrichmentRunsAfterFirstPicture(t *testing.T) {
	batchStarted := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "live-1"}, {ID: "live-2"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
		batchFn: func(ctx context.Context, ids []string) ([]hg.Series, error) {
			select {
			case batchStarted <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return []hg.Series{{ID: "live-2", Category: "action", Tags: []string{"war"}}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	prefs := hg.DefaultFeedPreferences()
	prefs.Liked = []string{"action"}
	prefs.Disliked = []string{"war"}
	if err := hg.WriteFeedPreferences(a.hgDir(), prefs); err != nil {
		t.Fatal(err)
	}
	a.ensureHG()
	t.Cleanup(a.hgStopPlayer)
	a.hgEnsureFeed(hgDiscoverChannels[0])
	hgFeedWait(t, a, func() bool {
		return a.hg.player != nil && a.hg.player.series.ID == "live-1" && a.hg.player.pl.vp != nil
	})
	select {
	case <-batchStarted:
	default:
		t.Fatal("enrichment batch did not start")
	}
	f := a.hgActiveFeed()
	if !slices.Contains(hgFeedIDs(f.items), "live-2") {
		t.Fatal("pending candidate disappeared before enrichment returned")
	}
	unblock()
	hgFeedWait(t, a, func() bool { return !slices.Contains(hgFeedIDs(f.items), "live-2") })
	if f.seen["live-2"] {
		t.Fatal("candidate removed by enrichment is still marked seen")
	}
	if a.hg.player.series.ID != "live-1" {
		t.Fatalf("enriched blocking replaced visible series: %s", a.hg.player.series.ID)
	}
}

func TestHGFeedKeepsCachedPlaybackWhenLiveRefreshFails(t *testing.T) {
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{}, errors.New("offline")
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	writeHGFeedCache(t, a, []hg.Series{{ID: "cached-1"}, {ID: "cached-2"}})
	a.ensureHG()
	t.Cleanup(a.hgStopPlayer)
	a.hgEnsureFeed(hgDiscoverChannels[0])
	hgFeedWait(t, a, func() bool {
		return a.hg.player != nil && a.hg.player.series.ID == "cached-1" && a.hg.player.pl.vp != nil
	})
	f := a.hgActiveFeed()
	hgFeedWait(t, a, func() bool { return !f.loading })
	if f.err.Kind != hg.ErrKindNone || !slices.Contains(hgFeedIDs(f.items), "cached-2") {
		t.Fatalf("live failure interrupted the cached queue: err=%+v items=%v", f.err, hgFeedIDs(f.items))
	}
	a.hgStepSeries(1)
	hgFeedWait(t, a, func() bool {
		return a.hg.player.series.ID == "cached-2" && a.hg.player.pl.vp != nil
	})
}

// 看完整 (#251) leaves 刷剧 for the drama's 详情, where any episode plays and
// ↓ no longer moves to another drama; Back comes back to 刷剧 on that drama.
func TestHGFeedWatchWholeOpensDetailAndComesBack(t *testing.T) {
	t.Parallel()
	svc := &stubHGService{
		discoverFn: func(_ context.Context, channel, _ string) (hg.Page[hg.Series], error) {
			if channel != "推荐" {
				return hg.Page[hg.Series]{}, nil
			}
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "s1", Title: "逆袭龙王"}, {ID: "s2", Title: "太奶奶驾到"}, {ID: "s3", Title: "闪婚总裁"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}, {ID: id + "-2", Index: 2}}, nil
		},
	}
	a, tt := newHGTestApp(t, svc)
	a.switchMode(modeHongguo)
	a.hgSelectRoot(hgRootDiscover)
	tt.Frame()
	if err := tt.Click("刷剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	playing := func() string {
		if hp := a.hg.player; hp != nil && hp.feed != nil && a.hgPlaying() && len(hp.episodes) > 0 {
			return hp.series.ID
		}
		return ""
	}
	waitUntil(t, a, tt, "a drama playing in 刷剧", func() bool { return playing() != "" })
	drama := playing()

	tt.Move(400, 200) // the top bar shows
	tt.Frame()
	if err := tt.Click("看完整"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if top := a.hg.top(); top == nil || top.kind != hgPageDetail || top.seriesID != drama || a.hg.player != nil {
		t.Fatalf("看完整 on %s: page %+v, player %v", drama, top, a.hg.player != nil)
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	waitUntil(t, a, tt, "刷剧 on the same drama after Back", func() bool { return playing() == drama })
	if a.hg.root != hgRootFeed {
		t.Fatalf("Back from 看完整 left 刷剧 for root %v", a.hg.root)
	}
}
