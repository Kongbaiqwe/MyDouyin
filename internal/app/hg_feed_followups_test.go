package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/testutil"
)

func TestHGFeedFollowupEnrichmentUsesSavedPreferences(t *testing.T) {
	first := make([]hg.Series, 25)
	for index := range first {
		first[index].ID = strconv.Itoa(index)
	}
	enrich := make(chan struct{})
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(_ context.Context, _, cursor string) (hg.Page[hg.Series], error) {
			if cursor == "" {
				return hg.Page[hg.Series]{Items: first, Cursor: "next", HasMore: true}, nil
			}
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "candidate", Category: "动作"}}}, nil
		},
		episodesFn: hgFeedHoldEpisodes,
		batchFn: func(ctx context.Context, ids []string) ([]hg.Series, error) {
			if slices.Contains(ids, "candidate") {
				select {
				case <-enrich:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return []hg.Series{{ID: "candidate", Tags: []string{"动作", "补全"}}}, nil
			}
			return nil, nil
		},
	}}
	a := newHGFeedTest(t, svc)
	prefs := a.hgUIPreferences()
	prefs.Disliked = []string{"动作"}
	if !a.hgUIWritePreferences(prefs) {
		t.Fatal(a.toast)
	}
	a.hgEnsureFeed("channel")
	f := a.hgActiveFeed()
	hgFeedWait(t, a, func() bool { return f.index == 0 })
	a.hgStepSeries(1)
	hgFeedWait(t, a, func() bool { return f.prefetch != nil && !f.loading })
	prefs.Disliked = nil
	if !a.hgUIWritePreferences(prefs) {
		t.Fatal(a.toast)
	}
	for range 12 {
		f.lastNav = time.Time{}
		a.hgStepSeries(1)
	}
	hgFeedWait(t, a, func() bool { return slices.Contains(hgFeedIDs(f.items), "candidate") })
	close(enrich)
	hgFeedWait(t, a, func() bool {
		for _, item := range f.items {
			if item.ID == "candidate" {
				return slices.Contains(item.Tags, "补全")
			}
		}
		return f.prefetch == nil && !f.hasMore
	})
	retained := slices.Contains(hgFeedIDs(f.items), "candidate")
	t.Logf("admitted=true retained_after_enrichment=%v seen=%v", retained, f.seen["candidate"])
	if !retained {
		t.Fatal("candidate did not survive admission and enrichment after removing the disliked label")
	}
}

func TestHGFeedFollowupRestoredAutoplaySurvivesPageError(t *testing.T) {
	var calls atomic.Int32
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			if calls.Add(1) == 1 {
				return hg.Page[hg.Series]{}, errors.New("temporary network failure")
			}
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "fifth"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
		seasonsFn: func(_ context.Context, id string) ([]hg.Season, error) {
			return []hg.Season{{SeriesID: id, Current: true}}, nil
		},
	}, resolveFn: hgFeedTestPlayback}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	t.Cleanup(a.hgStopPlayer)
	a.cacheDir = testutil.PersistentTempDir(t)
	prefs := a.hgUIPreferences()
	prefs.AutoPlay = true
	if !a.hgUIWritePreferences(prefs) {
		t.Fatal(a.toast)
	}
	items := []hg.Series{{ID: "first"}, {ID: "second"}, {ID: "third"}, {ID: "fourth"}}
	writeJSONAtomic(filepath.Join(a.cacheDir, "hg-feed-position.json"), hgFeedSnapshot{
		SavedAt: time.Now(), Channel: "channel", Cursor: "next", HasMore: true,
		Items: items, Index: 2, Shown: 2, Current: items[2],
		Seen:    map[string]bool{"first": true, "second": true, "third": true, "fourth": true},
		Cursors: map[string]bool{"": true, "next": true}, Reasons: map[string]string{},
	})
	a.hgEnsureFeed("channel")
	f := a.hgActiveFeed()
	hgFeedWait(t, a, func() bool { return !f.loading && a.hg.player.pl.vp != nil })
	if a.hg.player.series.ID != "third" || calls.Load() != 1 {
		t.Fatalf("unexpected restored state: series=%q calls=%d", a.hg.player.series.ID, calls.Load())
	}
	hp := a.hg.player
	hp.pl.vp.(*fakeHGVideoPlayer).setErr(io.EOF)
	a.hgTick(hp, time.Minute, time.Minute)
	hgFeedWait(t, a, func() bool {
		return a.hg.player.series.ID == "fourth" && a.hg.player.pl.vp != nil || f.advance && f.err.Kind != hg.ErrKindNone
	})
	t.Logf("series=%s advance=%v feed_error=%d", a.hg.player.series.ID, f.advance, f.err.Kind)
	if a.hg.player.series.ID != "fourth" || f.advance || f.err.Kind != hg.ErrKindNone {
		t.Fatal("pagination failure blocked autoplay of the queued series")
	}
	hgFeedWait(t, a, func() bool { return slices.Contains(hgFeedIDs(f.items), "fifth") })
	if calls.Load() != 2 {
		t.Fatalf("expected one retry, got %d calls total", calls.Load())
	}
}

func TestHGFeedFollowupSlowWarmFallsBackWithTimeToResolve(t *testing.T) {
	started := make(chan struct{})
	var calls, canceled atomic.Int32
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(context.Context, string, string) (hg.Page[hg.Series], error) {
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "first"}, {ID: "second"}}}, nil
		},
		episodesFn: func(_ context.Context, id string) ([]hg.Episode, error) {
			return []hg.Episode{{ID: id + "-1", Index: 1}}, nil
		},
	}, resolveFn: func(ctx context.Context, id string) (hg.Playback, error) {
		if id != "second-1" {
			return hgFeedTestPlayback(ctx, id)
		}
		delay := 12 * time.Second
		if calls.Add(1) == 1 {
			close(started)
			delay = 19 * time.Second
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				canceled.Add(1)
			}
			return hg.Playback{}, ctx.Err()
		case <-timer.C:
			if delay == 19*time.Second {
				return hg.Playback{}, context.DeadlineExceeded
			}
			return hgFeedTestPlayback(ctx, id)
		}
	}}
	a, _, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	t.Cleanup(a.hgStopPlayer)
	a.hgEnsureFeed("channel")
	hgFeedWait(t, a, func() bool { return a.hg.player.series.ID == "first" })
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("warm resolve did not start")
	}
	start := time.Now()
	a.hgStepSeries(1)
	deadline := time.NewTimer(33 * time.Second)
	defer deadline.Stop()
	hp := a.hg.player
	for hp.loading {
		select {
		case apply := <-a.posted:
			apply()
		case <-deadline.C:
			t.Fatal("foreground resolve never finished")
		}
	}
	elapsed := time.Since(start)
	t.Logf("ready=%v elapsed=%s resolves=%d canceled=%d", hp.pl.vp != nil, elapsed, calls.Load(), canceled.Load())
	if hp.pl.vp == nil || calls.Load() != 2 || canceled.Load() != 1 || elapsed >= 15*time.Second {
		t.Fatalf("foreground resolve failed to recover promptly: %+v", hp.errInfo)
	}
}

func TestHGFeedFollowupRefreshReusesStagedCursor(t *testing.T) {
	first := make([]hg.Series, 25)
	for index := range first {
		first[index].ID = strconv.Itoa(index)
	}
	var calls atomic.Int32
	svc := &playerStubHGService{stubHGService: stubHGService{
		discoverFn: func(_ context.Context, _, cursor string) (hg.Page[hg.Series], error) {
			if cursor == "" {
				return hg.Page[hg.Series]{Items: first, Cursor: "next", HasMore: true}, nil
			}
			calls.Add(1)
			return hg.Page[hg.Series]{Items: []hg.Series{{ID: "refreshed"}}}, nil
		},
		episodesFn: hgFeedHoldEpisodes,
	}}
	a := newHGFeedTest(t, svc)
	a.hgEnsureFeed("channel")
	f := a.hgActiveFeed()
	hgFeedWait(t, a, func() bool { return f.index == 0 })
	a.hgStepSeries(1)
	hgFeedWait(t, a, func() bool { return f.prefetch != nil && !f.loading })
	a.hgRefreshRecommendation()
	hgFeedWait(t, a, func() bool { return a.hg.player.series.ID == "refreshed" })
	t.Logf("cursor_requests=%d", calls.Load())
	if calls.Load() != 1 {
		t.Fatalf("staged cursor requested %d times", calls.Load())
	}
}

func TestHGFeedFollowupFortySwipes(t *testing.T) {
	for _, replay := range []struct {
		name          string
		initial, runs int
		period        time.Duration
	}{
		{"220ms", 29, 40, 220 * time.Millisecond},
		{"350ms", 29, 40, 350 * time.Millisecond},
		{"six-initial", 6, 30, 350 * time.Millisecond},
	} {
		t.Run(replay.name, func(t *testing.T) {
			const pageDelay = 4660 * time.Millisecond
			requests := make(chan time.Time, 8)
			svc := &playerStubHGService{stubHGService: stubHGService{
				discoverFn: func(ctx context.Context, _, cursor string) (hg.Page[hg.Series], error) {
					base, size := 0, replay.initial
					if cursor != "" {
						base, _ = strconv.Atoi(cursor)
						size = 6
						requests <- time.Now()
						timer := time.NewTimer(pageDelay)
						defer timer.Stop()
						select {
						case <-timer.C:
						case <-ctx.Done():
							return hg.Page[hg.Series]{}, ctx.Err()
						}
					}
					items := make([]hg.Series, size)
					for index := range items {
						items[index].ID = strconv.Itoa(base + index)
						if cursor != "" {
							items[index].Category = "动作"
						}
					}
					return hg.Page[hg.Series]{Items: items, Cursor: strconv.Itoa(base + size), HasMore: true}, nil
				},
				episodesFn: hgFeedHoldEpisodes,
			}}
			a := newHGFeedTest(t, svc)
			prefs := a.hgUIPreferences()
			prefs.Liked = []string{"动作"}
			if !a.hgUIWritePreferences(prefs) {
				t.Fatal(a.toast)
			}
			a.hgEnsureFeed("channel")
			f := a.hgActiveFeed()
			hgFeedWait(t, a, func() bool { return f.index == 0 })
			start := time.Now()
			var blocked []int
			var longest time.Duration
			for swipe := 1; swipe <= replay.runs; swipe++ {
				timer := time.NewTimer(replay.period)
			waitForSwipe:
				for {
					select {
					case apply := <-a.posted:
						apply()
					case <-timer.C:
						break waitForSwipe
					}
				}
				position := f.offset + f.index
				from := time.Now()
				pending := f.advance
				a.hgStepSeries(1)
				if f.offset+f.index == position {
					if !pending {
						blocked = append(blocked, swipe)
					}
					if replay.initial == 6 {
						continue
					}
					hgFeedWaitForReplay(t, a, func() bool { return f.offset+f.index > position })
					longest = max(longest, time.Since(from))
				}
				if id := a.hg.player.series.ID; id != strconv.Itoa(f.offset+f.index) {
					t.Fatalf("swipe %d changed the display order: got %q", swipe, id)
				}
			}
			var requestOffsets []string
			for len(requests) > 0 {
				requestOffsets = append(requestOffsets, fmt.Sprint((<-requests).Sub(start).Round(time.Millisecond)))
			}
			advances := f.offset + f.index
			if replay.initial == 6 {
				t.Logf("input=%d advanced=%d bottom_stalls=%d blocked_at=%v requests_after=%v", replay.runs, advances, len(blocked), blocked, requestOffsets)
				return
			}
			t.Logf("swipes=%d advanced=%d blocked_at=%v longest_wait=%s requests_after=%v", replay.runs, advances, blocked, longest, requestOffsets)
			if advances != replay.runs {
				t.Fatal("did not process all navigation inputs")
			}
			if replay.period == 350*time.Millisecond && len(blocked) > 0 {
				t.Fatal("slow pages blocked navigation at the sustainable initial queue size")
			}
			if replay.period == 220*time.Millisecond && (longest >= 2400*time.Millisecond || len(blocked) > 1) {
				t.Fatal("pagination introduced delay beyond the serial cursor limit")
			}
		})
	}
}
