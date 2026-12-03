package app

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/hg"
)

func TestHGFeedLowWaterFetchesNextPageBeforeQueueEnds(t *testing.T) {
	nextPageStarted := make(chan struct{}, 1)
	releaseNextPage := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-releaseNextPage:
		default:
			close(releaseNextPage)
		}
	})
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(ctx context.Context, _, cursor string) (hg.Page[hg.Series], error) {
			if cursor == "" {
				items := make([]hg.Series, 18)
				for i := range items {
					items[i].ID = fmt.Sprintf("first-%02d", i)
				}
				return hg.Page[hg.Series]{Items: items, Cursor: "next", HasMore: true}, nil
			}
			nextPageStarted <- struct{}{}
			select {
			case <-releaseNextPage:
			case <-ctx.Done():
				return hg.Page[hg.Series]{}, ctx.Err()
			}
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "next-1"}, {ID: "next-2"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.ensureHG()
	t.Cleanup(a.hgStopPlayer)
	a.hgEnsureFeed("channel")
	hgFeedWait(t, a, func() bool {
		return a.hg.player != nil && a.hg.player.series.ID == "first-00" && !a.hg.player.listLoading
	})
	f := a.hgActiveFeed()
	hgFeedWait(t, a, func() bool { return !f.loading })

	for i := 1; i <= hgFeedLowWater; i++ {
		f.lastNav = time.Time{}
		a.hgStepSeries(1)
		if f.index != i {
			t.Fatalf("swipe %d stopped at index %d, remaining=%d", i, f.index, len(f.items)-f.index-1)
		}
	}
	select {
	case <-nextPageStarted:
	case <-time.After(time.Second):
		t.Fatalf("next page did not start with %d items still queued (low water %d)", len(f.items)-f.index-1, hgFeedLowWater)
	}
	if !f.loading {
		t.Fatal("page prefetch is not visible while it is in flight")
	}

	a.hgFetchFeedPage()
	a.hgFetchFeedPage()
	svc.mu.Lock()
	nextCalls := 0
	for _, call := range svc.discoverCalls {
		if call == "channel:next" {
			nextCalls++
		}
	}
	svc.mu.Unlock()
	if nextCalls != 1 {
		t.Fatalf("in-flight page was requested %d times, want 1", nextCalls)
	}
}

func TestHGFeedThirtySwipesDoNotWaitForPagination(t *testing.T) {
	const (
		pageDelay   = 300 * time.Millisecond
		swipePeriod = 40 * time.Millisecond
		swipes      = 30
	)
	var page atomic.Int32
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(ctx context.Context, _, _ string) (hg.Page[hg.Series], error) {
			select {
			case <-time.After(pageDelay):
			case <-ctx.Done():
				return hg.Page[hg.Series]{}, ctx.Err()
			}
			n := int(page.Add(1) - 1)
			items := make([]hg.Series, 6)
			for i := range items {
				items[i].ID = fmt.Sprintf("live-%02d", n*6+i)
			}
			return hg.Page[hg.Series]{Items: items, Cursor: fmt.Sprintf("page-%d", n+1), HasMore: true}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	cached := make([]hg.Series, 16)
	for i := range cached {
		cached[i].ID = fmt.Sprintf("cached-%02d", i)
	}
	writeHGFeedCache(t, a, cached)
	a.ensureHG()
	t.Cleanup(a.hgStopPlayer)
	a.hgEnsureFeed(hgDiscoverChannels[0])
	hgFeedWait(t, a, func() bool {
		return a.hg.player != nil && a.hg.player.series.ID == "cached-00" && !a.hg.player.listLoading
	})
	f := a.hgActiveFeed()
	hgFeedWait(t, a, func() bool { return !f.loading && !a.hg.player.listLoading })

	ticker := time.NewTicker(swipePeriod)
	defer ticker.Stop()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	advances, blocked, longestWait := 0, 0, time.Duration(0)
	lastPosition := f.offset + f.index
	var waitStart time.Time
	position := func() int { return f.offset + f.index }
	noteAdvance := func() {
		if position() == lastPosition {
			return
		}
		if !waitStart.IsZero() {
			if wait := time.Since(waitStart); wait > longestWait {
				longestWait = wait
			}
			waitStart = time.Time{}
		}
		lastPosition = position()
		advances++
	}
	for advances < swipes {
		select {
		case apply := <-a.posted:
			apply()
			noteAdvance()
		case <-ticker.C:
			f.lastNav = time.Time{}
			atBottom := f.index+1 >= len(f.items)
			a.hgStepSeries(1)
			noteAdvance()
			if atBottom && position() == lastPosition {
				blocked++
				if waitStart.IsZero() {
					waitStart = time.Now()
				}
			}
		case <-deadline.C:
			svc.mu.Lock()
			discoverCalls := len(svc.discoverCalls)
			svc.mu.Unlock()
			t.Fatalf("only %d/%d swipes completed; blocked=%d longest_wait=%s queue=%d index=%d shown=%d advance=%v stopped=%v err=%+v loading=%v has_more=%v discovers=%d",
				advances, swipes, blocked, longestWait, len(f.items), f.index, f.shown, f.advance, f.stopped, f.err, f.loading, f.hasMore, discoverCalls)
		}
	}
	t.Logf("swipes=%d blocked=%d longest_wait=%s", advances, blocked, longestWait)
	if blocked != 0 {
		t.Fatalf("thirty swipes hit pagination %d times; longest wait %s (scaled from %s page latency and %s swipe cadence)",
			blocked, longestWait, pageDelay, swipePeriod)
	}
}

func TestHGFeedPrewarmAheadReadyBeforeNavigation(t *testing.T) {
	started := make(chan string, hgFeedPrewarmAhead)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	var callsMu sync.Mutex
	calls := map[string]int{}
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{
				{ID: "first"}, {ID: "second"}, {ID: "third"}, {ID: "fourth"}, {ID: "fifth"}, {ID: "sixth"},
			}}, nil
		},
		episodesFn: func(ctx context.Context, id string) ([]hg.Episode, error) {
			callsMu.Lock()
			calls[id]++
			callsMu.Unlock()
			switch id {
			case "second", "third", "fourth":
				started <- id
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.ensureHG()
	t.Cleanup(a.hgStopPlayer)
	a.hgEnsureFeed("channel")
	hgFeedWait(t, a, func() bool { return a.hg.player != nil && a.hg.player.series.ID == "first" })

	seen := map[string]bool{}
	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	for len(seen) < hgFeedPrewarmAhead {
		select {
		case id := <-started:
			seen[id] = true
		case <-timeout.C:
			t.Fatalf("prewarm did not start all %d upcoming series in parallel: %v", hgFeedPrewarmAhead, seen)
		}
	}
	unblock()
	f := a.hgActiveFeed()
	quality := a.hg.player.quality
	for _, id := range []string{"second", "third", "fourth"} {
		id := id
		hgFeedWait(t, a, func() bool {
			warm := f.warmFor(id, quality)
			return warm != nil && warm.playback != nil
		})
	}

	for _, id := range []string{"second", "third", "fourth"} {
		callsMu.Lock()
		before := calls[id]
		callsMu.Unlock()
		f.lastNav = time.Time{}
		a.hgStepSeries(1)
		hgFeedWait(t, a, func() bool {
			return a.hg.player != nil && a.hg.player.series.ID == id && a.hg.player.pl.vp != nil
		})
		callsMu.Lock()
		after := calls[id]
		callsMu.Unlock()
		if after != before {
			t.Fatalf("%s was listed %d more times after a ready prewarm was consumed", id, after-before)
		}
	}
}

func TestHGFeedNavigationDebounceRemains(t *testing.T) {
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
	hgFeedWait(t, a, func() bool { return a.hg.player != nil && a.hg.player.series.ID == "first" })
	f := a.hgActiveFeed()

	a.hgStepSeries(1)
	if a.hg.player.series.ID != "second" {
		t.Fatalf("first swipe moved to %q", a.hg.player.series.ID)
	}
	a.hgStepSeries(1)
	if a.hg.player.series.ID != "second" {
		t.Fatal("navigation debounce did not suppress the repeated swipe")
	}
	f.lastNav = time.Now().Add(-hgFeedNavDebounce - time.Millisecond)
	a.hgStepSeries(1)
	if a.hg.player.series.ID != "third" {
		t.Fatalf("swipe after the debounce moved to %q", a.hg.player.series.ID)
	}
}
