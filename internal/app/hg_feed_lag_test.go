package app

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/testutil"
)

func TestHGFeedRestoredQueuePrefetchesBeforeBottom(t *testing.T) {
	const pageDelay = 4660 * time.Millisecond
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(ctx context.Context, _, cursor string) (hg.Page[hg.Series], error) {
			if cursor != "next" {
				return hg.Page[hg.Series]{}, fmt.Errorf("unexpected cursor %q", cursor)
			}
			select {
			case <-time.After(pageDelay):
			case <-ctx.Done():
				return hg.Page[hg.Series]{}, ctx.Err()
			}
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "fifth"}}}, nil
		},
		episodesFn: hgFeedHoldEpisodes,
	}}
	a := newHGFeedTest(t, svc)
	a.cacheDir = testutil.PersistentTempDir(t)
	items := []hg.Series{{ID: "first"}, {ID: "second"}, {ID: "third"}, {ID: "fourth"}}
	writeJSONAtomic(filepath.Join(a.cacheDir, "hg-feed-position.json"), hgFeedSnapshot{
		SavedAt: time.Now(), Channel: "channel", Cursor: "next", HasMore: true,
		Items: items, Index: 2, Shown: 2, Current: items[2],
		Seen:    map[string]bool{"first": true, "second": true, "third": true, "fourth": true},
		Cursors: map[string]bool{"": true, "next": true}, Reasons: map[string]string{},
	})
	a.hgEnsureFeed("channel")
	f := a.hgActiveFeed()
	startedOnRestore := f.loading
	for _, id := range []string{"fourth", "fifth"} {
		if id == "fifth" {
			timer := time.NewTimer(pageDelay + 100*time.Millisecond)
			for tick := false; !tick; {
				select {
				case apply := <-a.posted:
					apply()
				case <-timer.C:
					tick = true
				}
			}
		}
		f.lastNav = time.Time{}
		start := time.Now()
		a.hgStepSeries(1)
		if a.hg.player.series.ID != id {
			hgFeedWaitForReplay(t, a, func() bool { return a.hg.player.series.ID == id })
			t.Logf("series=%s blocked=1 longest_wait=%s", id, time.Since(start))
			if startedOnRestore {
				t.Errorf("navigation to %s waited for pagination", id)
			}
		} else {
			t.Logf("series=%s blocked=0 longest_wait=0s", id)
		}
	}
	if !startedOnRestore {
		t.Fatal("snapshot continuation was not requested on restore")
	}
}

func TestHGFeedSwitchReusesResolvingPrewarm(t *testing.T) {
	const resolveDelay = 140 * time.Millisecond
	started := make(chan struct{}, 1)
	gate := make(chan struct{})
	var lists, resolves, canceled atomic.Int32
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "first"}, {ID: "second"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			if id == "second" {
				lists.Add(1)
			}
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
	}, resolveFn: func(ctx context.Context, id string) (hg.Playback, error) {
		if id == "second-1" {
			if resolves.Add(1) == 1 {
				started <- struct{}{}
				select {
				case <-gate:
				case <-ctx.Done():
					canceled.Add(1)
					return hg.Playback{}, ctx.Err()
				}
			} else {
				select {
				case <-time.After(resolveDelay):
				case <-ctx.Done():
					return hg.Playback{}, ctx.Err()
				}
			}
		}
		return hgFeedTestPlayback(ctx, id)
	}}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	t.Cleanup(a.hgStopPlayer)
	a.hgEnsureFeed("channel")
	hgFeedWait(t, a, func() bool { return a.hg.player.series.ID == "first" })
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("prewarm did not start resolving")
	}
	start := time.Now()
	a.hgStepSeries(1)
	episodesReady := len(a.hg.player.episodes) == 1
	blocked := 0
	if a.hg.player.pl.vp == nil {
		blocked++
	}
	release := time.AfterFunc(resolveDelay/2, func() { close(gate) })
	defer release.Stop()
	hgFeedWait(t, a, func() bool { return a.hg.player.series.ID == "second" && a.hg.player.pl.vp != nil })
	t.Logf("episodes_ready_at_switch=%v list=%d resolve=%d canceled=%d blocked=%d longest_wait=%s",
		episodesReady, lists.Load(), resolves.Load(), canceled.Load(), blocked, time.Since(start))
	if !episodesReady || lists.Load() != 1 || resolves.Load() != 1 || canceled.Load() != 0 {
		t.Fatal("switch did not reuse the episode list and the in-flight resolution")
	}
}

func TestHGFeedSlowPageReplay(t *testing.T) {
	const (
		pageDelay   = 4660 * time.Millisecond
		swipePeriod = 350 * time.Millisecond
		swipes      = 30
	)
	first := make([]hg.Series, 29)
	for i := range first {
		first[i].ID = strconv.Itoa(i)
	}
	var requestedAt time.Time
	firstRequest := make(chan time.Time, 1)
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(ctx context.Context, _, cursor string) (hg.Page[hg.Series], error) {
			if cursor == "" {
				return hg.Page[hg.Series]{Items: first, Cursor: "29", HasMore: true}, nil
			}
			if cursor == "29" {
				firstRequest <- time.Now()
			}
			select {
			case <-time.After(pageDelay):
			case <-ctx.Done():
				return hg.Page[hg.Series]{}, ctx.Err()
			}
			base, err := strconv.Atoi(cursor)
			if err != nil {
				return hg.Page[hg.Series]{}, err
			}
			items := make([]hg.Series, 6)
			for i := range items {
				items[i].ID = strconv.Itoa(base + i)
				items[i].Category = "动作"
			}
			return hg.Page[hg.Series]{Items: items, Cursor: strconv.Itoa(base + 6), HasMore: true}, nil
		},
		episodesFn: hgFeedHoldEpisodes,
	}}
	a := newHGFeedTest(t, svc)
	prefs := hg.DefaultFeedPreferences()
	prefs.Liked = []string{"动作"}
	if err := hg.WriteFeedPreferences(a.hgDir(), prefs); err != nil {
		t.Fatal(err)
	}
	a.hgEnsureFeed("channel")
	f := a.hgActiveFeed()
	hgFeedWait(t, a, func() bool { return f.index == 0 })
	start := time.Now()
	ticker := time.NewTicker(swipePeriod)
	defer ticker.Stop()
	blocked, longest := 0, time.Duration(0)
	var order []string
	for range swipes {
		for tick := false; !tick; {
			select {
			case apply := <-a.posted:
				apply()
			case <-ticker.C:
				tick = true
			}
		}
		position := f.offset + f.index
		from := time.Now()
		a.hgStepSeries(1)
		if f.offset+f.index == position {
			blocked++
			hgFeedWaitForReplay(t, a, func() bool { return f.offset+f.index > position })
			longest = max(longest, time.Since(from))
		}
		order = append(order, a.hg.player.series.ID)
	}
	select {
	case requestedAt = <-firstRequest:
	default:
		t.Fatal("never requested the second page")
	}
	t.Logf("page_delay=%s swipe_period=%s swipes=%d requested_after=%s blocked=%d longest_wait=%s order=%v",
		pageDelay, swipePeriod, swipes, requestedAt.Sub(start), blocked, longest, order)
	initial := make([]string, swipes)
	for i := range initial {
		initial[i] = strconv.Itoa(i + 1)
	}
	if blocked != 0 || !slices.Equal(order, initial) {
		t.Fatal("slow replay hit bottom or admitted prefetched candidates ahead of the ranking boundary")
	}
}

func hgFeedHoldEpisodes(ctx context.Context, _ string) ([]hg.Episode, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func hgFeedWaitForReplay(t *testing.T, a *app, done func() bool) {
	t.Helper()
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()
	for !done() {
		select {
		case apply := <-a.posted:
			apply()
		case <-timer.C:
			t.Fatal("timed out waiting for replay to advance")
		}
	}
}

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
	close(releaseNextPage)
	hgFeedWait(t, a, func() bool { return f.prefetch != nil && f.prefetch.apply != nil })
	for i := 1; i <= 18-hgFeedLowWater; i++ {
		f.lastNav = time.Time{}
		a.hgStepSeries(1)
		if f.index != i || a.hg.player.series.ID != fmt.Sprintf("first-%02d", i) {
			t.Fatalf("swipe %d stopped at index %d, series=%s", i, f.index, a.hg.player.series.ID)
		}
		if i < 18-hgFeedLowWater && len(f.items) != 18 {
			t.Fatal("prefetched candidates joined the queue before the ranking boundary")
		}
	}
	hgFeedWait(t, a, func() bool { return len(f.items) == 20 && f.prefetch == nil })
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
			return warm != nil && warm.readyPlayback() != nil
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
