package app

import (
	"context"
	"errors"
	"os"
	"slices"
	"time"

	"douyin/internal/hg"
)

const (
	hgFeedBackBuffer   = 12
	hgFeedPageItems    = 6
	hgFeedLowWater     = 2 * hgFeedPageItems
	hgFeedFetchWater   = 5 * hgFeedPageItems
	hgFeedStagedPages  = 2
	hgFeedPrewarmAhead = 3
	hgFeedNavDebounce  = 200 * time.Millisecond
	hgFeedMaxEmpty     = 3
	hgFeedMaxFailures  = 3
	hgFeedWarmTTL      = 2 * time.Minute
)

type hgFeedState struct {
	channel                            string
	generation                         uint64
	ctx                                context.Context
	cancelContext                      context.CancelFunc
	page                               *hgPage
	items                              []hg.Series
	seen                               map[string]bool
	blockedLabels                      map[string][]string
	cursors                            map[string]bool
	index, shown, offset               int
	cursor                             string
	hasMore, loading, advance, stopped bool
	advanceFromSkip                    bool
	err                                hg.ErrorInfo
	advanceEpoch                       uint64
	failures                           int
	emptyPages                         int
	lastNav                            time.Time
	manualGeneration                   uint64
	warms                              []*hgFeedWarm
	reasons                            map[string]string
	traceStart                         time.Time
	traceShown                         bool
	seeded                             bool
	retained                           int
	resumeSeries                       hg.Series
	refresh                            *hgFeedState
	discover                           *hgFeedDiscover
	prefetch                           []hgFeedPagePrefetch
	prefetching                        bool
	prefetchLowWaterAt                 time.Time
	prefetchTimer                      *time.Timer
}

type hgFeedDiscover struct {
	feed         *hgFeedState
	cursor       string
	cancel       context.CancelFunc
	detach       func() bool
	reuse        func(hg.Page[hg.Series], time.Duration, error) bool
	advanceEpoch uint64
}

type hgFeedPagePrefetch struct {
	cursor  string
	page    hg.Page[hg.Series]
	latency time.Duration
}

func (f *hgFeedState) cancel() {
	if f.discover != nil {
		f.discover.cancel()
	}
	if f.cancelContext != nil {
		f.cancelContext()
	}
}

type hgFeedWarm struct {
	series, episode, quality string
	cancel                   context.CancelFunc
	episodes                 []hg.Episode
	playback                 *hg.Playback
	listReady, resolved      chan struct{}
	expires                  time.Time
	timer                    *time.Timer
}

func (w *hgFeedWarm) readyPlayback() *hg.Playback {
	select {
	case <-w.resolved:
		return w.playback
	default:
		return nil
	}
}

func (f *hgFeedState) clearWarm() {
	for _, warm := range f.warms {
		stopHGFeedWarm(warm)
	}
	f.warms = nil
}

func stopHGFeedWarm(warm *hgFeedWarm) {
	if warm == nil {
		return
	}
	warm.cancel()
	if warm.timer != nil {
		warm.timer.Stop()
	}
}

func (f *hgFeedState) ownsWarm(warm *hgFeedWarm) bool {
	if f == nil || warm == nil {
		return false
	}
	for _, owned := range f.warms {
		if owned == warm {
			return true
		}
	}
	return false
}

func (f *hgFeedState) warmFor(series, quality string) *hgFeedWarm {
	for _, warm := range f.warms {
		if warm.series == series && warm.quality == quality {
			return warm
		}
	}
	return nil
}

func (f *hgFeedState) takeWarm(series, quality string) *hgFeedWarm {
	for i, warm := range f.warms {
		if warm.series != series || warm.quality != quality {
			continue
		}
		f.warms = append(f.warms[:i], f.warms[i+1:]...)
		select {
		case <-warm.listReady:
		default:
			stopHGFeedWarm(warm)
			return nil
		}
		if len(warm.episodes) == 0 || !time.Now().Before(warm.expires) {
			stopHGFeedWarm(warm)
			return nil
		}
		if warm.timer != nil {
			warm.timer.Stop()
		}
		return warm
	}
	return nil
}

func (f *hgFeedState) keepWarms(series map[string]bool, quality string) {
	kept := f.warms[:0]
	for _, warm := range f.warms {
		if !series[warm.series] || warm.quality != quality {
			stopHGFeedWarm(warm)
			continue
		}
		kept = append(kept, warm)
	}
	f.warms = kept
}

func (f *hgFeedState) dropWarm(series string) {
	kept := f.warms[:0]
	for _, warm := range f.warms {
		if warm.series == series {
			stopHGFeedWarm(warm)
			continue
		}
		kept = append(kept, warm)
	}
	f.warms = kept
}

func (a *app) hgActiveFeed() *hgFeedState {
	if a.hg == nil || a.hg.player == nil {
		return nil
	}
	return a.hg.player.feed
}

func (a *app) hgEnsureFeed(channel string) {
	a.hgStartFeed(channel, false)
}

func hgFeedScopeChannel(scope string) string {
	if scope != "" {
		return scope
	}
	return hgDiscoverChannels[0]
}

func (a *app) hgSetFeedScope(scope string) {
	a.hgFeedScope = scope
	h := a.ensureHG()
	if h.parkedFeed != nil {
		h.feedScopeDirty = true
		return
	}
	if f := a.hgActiveFeed(); f != nil && h.player != nil && !h.player.viewing {
		a.hgStartFeed(hgFeedScopeChannel(scope), true)
	}
}

func hgResetFeed(f *hgFeedState, channel string) {
	if f == nil {
		return
	}
	if f.refresh != nil {
		f.refresh.cancel()
		f.refresh = nil
	}
	f.cancel()
	f.clearWarm()
	f.channel = channel
	f.generation++
	f.ctx, f.cancelContext = context.WithCancel(context.Background())
	f.items = nil
	f.seen = make(map[string]bool)
	f.blockedLabels = nil
	f.cursors = map[string]bool{"": true}
	f.index, f.shown, f.offset = -1, -1, 0
	f.cursor = ""
	f.hasMore, f.loading, f.advance, f.stopped = true, false, true, false
	f.advanceFromSkip = false
	f.err = hg.ErrorInfo{}
	f.advanceEpoch = 0
	f.failures, f.emptyPages = 0, 0
	f.lastNav = time.Time{}
	f.manualGeneration = 0
	f.reasons = make(map[string]string)
	f.traceStart = time.Now()
	f.traceShown = false
	f.seeded = false
	f.retained = 0
	f.resumeSeries = hg.Series{}
	f.clearPagePrefetch()
	if f.page != nil {
		f.page.title = channel
	}
}

func (a *app) hgStartFeed(channel string, refresh bool) {
	channel = hgFeedScopeChannel(hgFirstNonEmpty(channel, a.hgFeedScope))
	var saved hgFeedSnapshot
	if !refresh {
		saved = a.hgLoadFeedSnapshot(channel)
	}
	h := a.ensureHG()
	old := a.hgActiveFeed()
	if old != nil && old.channel == channel && !refresh {
		return
	}
	if refresh && old != nil && h.top() == old.page && h.player.series.ID != "" {
		a.hgRefreshFeed(old, channel)
		return
	}
	var page *hgPage
	var generation uint64 = 1
	quality := a.quality
	if old != nil && h.top() == old.page {
		page = old.page
		generation = old.generation + 1
		quality = h.player.quality
		old.cancel()
		old.clearWarm()
		old.clearPagePrefetch()
		a.hgReleaseActivePlayer()
	} else {
		a.hgStopPlayer()
		page = &hgPage{}
		h.stack = append(h.stack, page)
	}
	*page = hgPage{kind: hgPagePlayer, title: channel}
	ctx, cancel := context.WithCancel(context.Background())
	f := &hgFeedState{channel: channel, generation: generation, page: page, ctx: ctx, cancelContext: cancel,
		seen: make(map[string]bool), cursors: map[string]bool{"": true}, reasons: make(map[string]string),
		index: -1, shown: -1, hasMore: true, advance: true, traceStart: time.Now()}
	hgTracef("stage=feed-start channel=%s direct=%v http_proxy=%q https_proxy=%q",
		channel, a.hgDirect, os.Getenv("HTTP_PROXY"), os.Getenv("HTTPS_PROXY"))
	h.player = &hgPlayer{feed: f, quality: quality, drawerInit: true}
	if len(saved.Items) > 0 {
		f.items, f.index, f.shown, f.offset = saved.Items, saved.Index-1, saved.Shown, saved.Offset
		f.cursor, f.hasMore, f.cursors = saved.Cursor, saved.HasMore, saved.Cursors
		f.seen = saved.Seen
		if !a.hgReadFeedPreferences().RecommendOff {
			f.reasons = saved.Reasons
		}
		f.retained, f.resumeSeries = len(f.items), saved.Current
		a.hgContinueFeed(f)
		return
	}
	if !refresh {
		if added := a.hgSeedFeed(f); added > 0 {
			hgTracef("stage=feed-seed channel=%s items=%d elapsed=%s", channel, added, hgTraceDur(f.traceStart))
			a.post(func() {
				if a.hgActiveFeed() == f && f.index < 0 && f.ctx.Err() == nil {
					a.hgContinueFeed(f)
				}
			})
		}
	}
	a.hgFetchFeedPage()
}

func (a *app) hgFetchFeedPage() {
	a.hgFetchFeed(a.hgActiveFeed(), nil, nil)
}

func (a *app) hgRefreshFeed(old *hgFeedState, channel string) {
	if a.hg.svc == nil {
		a.toast = "红果服务不可用"
		return
	}
	if old.refresh != nil {
		old.refresh.cancel()
	}
	old.clearWarm()
	ctx, cancel := context.WithCancel(context.Background())
	detach := context.AfterFunc(old.ctx, cancel)
	f := &hgFeedState{channel: channel, generation: old.generation + 1, page: old.page, ctx: ctx,
		cancelContext: func() { detach(); cancel() }, seen: make(map[string]bool),
		cursors: map[string]bool{"": true}, reasons: make(map[string]string),
		index: -1, shown: -1, hasMore: true, advance: true, traceStart: time.Now()}
	if old.channel == channel {
		if old.blockedLabels == nil {
			old.blockedLabels = make(map[string][]string)
		}
		f.blockedLabels = old.blockedLabels
	}
	f.seen[a.hg.player.series.ID] = true
	if old.index >= 0 && old.index < len(old.items) {
		f.seen[old.items[old.index].ID] = true
	}
	if old.channel == channel && old.hasMore && old.cursor != "" {
		f.cursor = old.cursor
		f.cursors = map[string]bool{f.cursor: true}
	}
	old.refresh = f
	hgTracef("stage=feed-refresh-start channel=%s continuation=%v", channel, f.cursor != "")
	a.hgFetchFeed(f, old, detach)
}

func (a *app) hgFetchFeed(f, old *hgFeedState, detach func() bool) {
	if f == nil || f.loading {
		return
	}
	cursor, ok := f.nextDiscoverCursor()
	if !ok {
		return
	}
	if old != nil && old.channel == f.channel && cursor != "" {
		for _, staged := range old.prefetch {
			if staged.cursor == cursor {
				a.hgApplyFeedPage(f, old, detach, cursor, staged.page, staged.latency, nil)
				return
			}
		}
		if request := old.discover; request != nil && request.cursor == cursor {
			f.loading = true
			request.advanceEpoch = f.advanceEpoch
			request.reuse = func(page hg.Page[hg.Series], latency time.Duration, err error) bool {
				if f.ctx.Err() != nil || old.refresh != f || a.hg.top() != old.page {
					return false
				}
				f.loading = false
				if err == nil {
					old.prefetch = append(old.prefetch, hgFeedPagePrefetch{cursor: cursor, page: page, latency: latency})
				}
				a.hgApplyFeedPage(f, old, detach, cursor, page, latency, err)
				if err == nil && a.hgActiveFeed() == old {
					a.hgContinueFeed(old)
				}
				return err == nil
			}
			return
		}
	}
	h := a.hg
	if h.svc == nil {
		f.err = hg.ErrorInfo{Kind: hg.ErrKindOther, Message: "红果服务不可用", Retryable: true}
		return
	}
	f.loading = true
	svc := h.svc
	parent, cancelRequest := context.WithCancel(context.WithoutCancel(f.ctx))
	request := &hgFeedDiscover{feed: f, cursor: cursor, cancel: cancelRequest, detach: context.AfterFunc(f.ctx, cancelRequest), advanceEpoch: f.advanceEpoch}
	f.discover = request
	channel := f.channel
	stage := old == nil && cursor != "" && (len(f.prefetch) > 0 || len(f.items)-f.index-1 >= hgFeedLowWater)
	f.prefetching = stage
	go func() {
		ctx, cancel := context.WithTimeout(parent, hgRequestTimeout)
		defer cancel()
		discoverStart := time.Now()
		page, err := svc.Discover(ctx, channel, cursor)
		discoverDur := time.Since(discoverStart)
		hgTracef("stage=feed-discover channel=%s dur=%s items=%d err=%v", channel, discoverDur, len(page.Items), err)
		a.post(func() {
			defer request.cancel()
			request.detach()
			f := request.feed
			active := a.hgActiveFeed()
			if parent.Err() != nil || f.ctx.Err() != nil || f.discover != request || (old == nil && active != f) ||
				(old != nil && (active != old || old.refresh != f || h.top() != old.page)) {
				return
			}
			f.discover = nil
			f.loading = false
			f.prefetching = false
			if old == nil && err != nil && request.advanceEpoch != f.advanceEpoch {
				hgTracef("stage=feed-live-error-stale channel=%s elapsed=%s cursor=%q err=%v",
					f.channel, hgTraceDur(f.traceStart), request.cursor, err)
				return
			}
			if request.reuse != nil && request.reuse(page, discoverDur, err) {
				return
			}
			if stage && err == nil {
				f.prefetch = append(f.prefetch, hgFeedPagePrefetch{cursor: cursor, page: page, latency: discoverDur})
				a.hgContinueFeed(f)
				return
			}
			a.hgApplyFeedPage(f, old, detach, cursor, page, discoverDur, err)
		})
	}()
}

func (f *hgFeedState) nextDiscoverCursor() (string, bool) {
	if !f.hasMore || f.stopped || len(f.prefetch) >= hgFeedStagedPages {
		return "", false
	}
	if len(f.prefetch) == 0 {
		return f.cursor, true
	}
	last := f.prefetch[len(f.prefetch)-1].page
	if !last.HasMore || last.Cursor == "" || f.cursors[last.Cursor] || slices.ContainsFunc(f.prefetch, func(staged hgFeedPagePrefetch) bool {
		return staged.cursor == last.Cursor
	}) {
		return "", false
	}
	return last.Cursor, true
}

func (a *app) hgApplyFeedPage(f, old *hgFeedState, detach func() bool, cursor string, page hg.Page[hg.Series], discoverDur time.Duration, err error) {
	h := a.hg
	hgTracef("stage=feed-page channel=%s elapsed=%s discovered=%s enriched=async items=%d",
		f.channel, hgTraceDur(f.traceStart), discoverDur, len(page.Items))
	if err != nil {
		if old != nil {
			if !hgFeedTerminal(err) && a.hgRefreshFirstPage(f, old, detach) {
				return
			}
			old.refresh = nil
			f.cancel()
			a.toast = hgFeedError(err).Message
			return
		}
		if (cursor != "" || f.seeded) && f.shown >= 0 {
			queued := f.index+1 < len(f.items) || len(f.prefetch) > 0
			if f.advance {
				prefs := hgFeedSignalSnapshot{prefs: a.hgReadFeedPreferences()}
				queued = slices.ContainsFunc(f.items[f.index+1:], func(series hg.Series) bool {
					return !h.player.hgFeedHasSeason(series.ID) && !f.isBlocked(series, prefs)
				})
			}
			if queued {
				if len(f.prefetch) == 0 {
					f.resetPrefetchBoundary()
				}
				hgTracef("stage=feed-live-error-deferred channel=%s elapsed=%s err=%v",
					f.channel, hgTraceDur(f.traceStart), err)
				if f.advance && !f.stopped && f.err.Kind == hg.ErrKindNone && h.top() == f.page {
					a.hgAdvanceQueuedFeed(f)
				}
				return
			}
		}
		f.err = hgFeedError(err)
		f.resetPrefetchBoundary()
		f.emptyPages = 0
		f.clearWarm()
		return
	}
	current := a.hgFeedSignals()
	if old != nil {
		f.seen[h.player.series.ID] = true
		if old.index >= 0 && old.index < len(old.items) {
			f.seen[old.items[old.index].ID] = true
		}
	}
	added := a.hgMergeFeedPage(f, page.Items, current, f.seeded && cursor == "")
	f.hasMore = page.HasMore && page.Cursor != "" && !f.cursors[page.Cursor]
	if f.hasMore {
		f.cursor = page.Cursor
		f.cursors[page.Cursor] = true
	}
	if cursor == "" {
		a.saveHGDiscoverCache(f.channel, page.Items)
	}
	if old != nil {
		if added == 0 {
			f.emptyPages++
			if f.hasMore && f.emptyPages < hgFeedMaxEmpty {
				a.hgFetchFeed(f, old, detach)
				return
			}
			if a.hgRefreshFirstPage(f, old, detach) {
				return
			}
			old.refresh = nil
			f.cancel()
			a.toast = "没有找到其他可推荐的剧"
			return
		}
		detach()
		old.refresh = nil
		if old.channel == f.channel && f.hasMore {
			for i, staged := range old.prefetch {
				if staged.cursor == f.cursor {
					f.prefetch = old.prefetch[i:]
					break
				}
			}
			if request := old.discover; request != nil {
				if next, ok := f.nextDiscoverCursor(); ok && next == request.cursor && request.detach() {
					old.discover = nil
					request.feed = f
					request.reuse = nil
					request.advanceEpoch = f.advanceEpoch
					request.detach = context.AfterFunc(f.ctx, request.cancel)
					f.discover, f.loading, f.prefetching = request, true, old.prefetching
				}
			}
		}
		old.cancel()
		old.clearWarm()
		old.clearPagePrefetch()
		h.player.feed = f
	}
	if added == 0 {
		f.emptyPages++
		if f.hasMore && f.emptyPages >= hgFeedMaxEmpty {
			f.err = hg.ErrorInfo{Kind: hg.ErrKindOther, Message: "连续多页没有可推荐的剧", Retryable: true}
			return
		}
	} else {
		f.emptyPages = 0
		start := max(f.shown+1, f.retained)
		current.rank(f.items[start:], f.offset+start, f.reasons)
	}
	a.hgSaveFeedSnapshot(f)
	a.hgContinueFeed(f)
	enrichSignals := current
	enrichItems := slices.Clone(page.Items)
	parent, svc, channel := f.ctx, h.svc, f.channel
	go func() {
		start := time.Now()
		enrichSignals.enrich(parent, svc, enrichItems)
		hgTracef("stage=feed-enrich channel=%s dur=%s", channel, hgTraceDur(start))
		a.post(func() {
			if parent.Err() == nil {
				a.hgApplyFeedEnrichment(f, enrichItems, enrichSignals)
			}
		})
	}()
}

func (a *app) hgRefreshFirstPage(f, old *hgFeedState, detach func() bool) bool {
	if f.cursors[""] {
		return false
	}
	f.cursor, f.hasMore, f.emptyPages = "", true, 0
	f.cursors = map[string]bool{"": true}
	a.hgFetchFeed(f, old, detach)
	return true
}

// hgSeedFeed primes the recommendation feed from the local discover snapshot
// so the first card can start resolving while the live page is still in flight.
func (a *app) hgSeedFeed(f *hgFeedState) int {
	h := a.hg
	if h == nil || f == nil || f.channel == "" {
		return 0
	}
	items := h.discoverList(f.channel).items
	if len(items) == 0 {
		return 0
	}
	signals := a.hgFeedSignals()
	added := 0
	for _, series := range items {
		if added >= hgCacheMaxItems {
			break
		}
		if series.ID == "" || f.seen[series.ID] {
			continue
		}
		if meta, ok := signals.metadata[series.ID]; ok {
			series.Category = hgFirstNonEmpty(series.Category, meta.Category)
			if len(meta.Tags) > 0 {
				series.Tags = append(slices.Clone(series.Tags), meta.Tags...)
			}
		}
		if f.rememberIfBlocked(series, signals) {
			continue
		}
		f.seen[series.ID] = true
		f.items = append(f.items, series)
		added++
	}
	if added > 0 {
		f.seeded = true
	}
	return added
}

// hgMergeFeedPage keeps the visible prefix intact and replaces only the
// unshown queue with the newest live page, preserving dedupe and skipping.
func (a *app) hgMergeFeedPage(f *hgFeedState, items []hg.Series, signals hgFeedSignalSnapshot, refreshSeed bool) int {
	pending := map[string]bool{}
	kept := len(f.items)
	if refreshSeed {
		kept = min(f.shown+1, len(f.items))
		for _, series := range f.items[kept:] {
			pending[series.ID] = true
			delete(f.reasons, series.ID)
		}
		f.items = f.items[:kept]
	}
	added := 0
	for _, series := range items {
		if series.ID == "" {
			continue
		}
		if f.seen[series.ID] && !pending[series.ID] {
			continue
		}
		delete(pending, series.ID)
		if f.rememberIfBlocked(series, signals) {
			delete(f.seen, series.ID)
			continue
		}
		f.seen[series.ID] = true
		f.items = append(f.items, series)
		added++
	}
	hgTracef("stage=feed-merge shown=%d kept=%d pending_left=%d added=%d items=%d",
		f.shown, kept, len(pending), added, len(f.items))
	return added
}

// hgApplyFeedEnrichment updates only candidates after the shown prefix so a
// late metadata batch can never reorder or replace the video on screen.
func (a *app) hgApplyFeedEnrichment(f *hgFeedState, items []hg.Series, signals hgFeedSignalSnapshot) {
	if f == nil || a.hgActiveFeed() != f || f.ctx.Err() != nil {
		return
	}
	start := max(f.shown+1, f.retained)
	if start >= len(f.items) {
		return
	}
	signals.prefs = a.hgReadFeedPreferences()
	meta := make(map[string]hg.Series, len(items))
	for _, series := range items {
		if series.ID != "" {
			meta[series.ID] = series
		}
	}
	kept := f.items[:start]
	pending := make([]hg.Series, 0, len(f.items)-start)
	for _, item := range f.items[start:] {
		if enriched, ok := meta[item.ID]; ok {
			item.Category = hgFirstNonEmpty(item.Category, enriched.Category)
			if len(enriched.Tags) > 0 {
				item.Tags = slices.Clone(enriched.Tags)
			}
		}
		if f.rememberIfBlocked(item, signals) {
			delete(f.reasons, item.ID)
			delete(f.seen, item.ID)
			continue
		}
		pending = append(pending, item)
	}
	f.items = append(kept, pending...)
	if start < len(f.items) {
		signals.rank(f.items[start:], f.offset+start, f.reasons)
	}
	a.hgSaveFeedSnapshot(f)
}

func (f *hgFeedState) isBlocked(series hg.Series, signals hgFeedSignalSnapshot) bool {
	labels := f.blockedLabels[series.ID]
	return signals.blocked(series) || (len(labels) > 0 && signals.hasDislikedLabel(labels))
}

func (f *hgFeedState) rememberIfBlocked(series hg.Series, signals hgFeedSignalSnapshot) bool {
	if !f.isBlocked(series, signals) {
		return false
	}
	if labels := hgFeedLabels(series); len(labels) > 0 {
		if f.blockedLabels == nil {
			f.blockedLabels = make(map[string][]string)
		}
		known := f.blockedLabels[series.ID]
		for _, label := range labels {
			if !slices.Contains(known, label) {
				known = append(known, label)
			}
		}
		f.blockedLabels[series.ID] = known
	}
	return true
}

func (hp *hgPlayer) hgFeedHasSeason(id string) bool {
	return hp.viewing && slices.ContainsFunc(hp.seasons, func(season hg.Season) bool {
		return season.SeriesID == id
	})
}

func (a *app) hgAdvanceQueuedFeed(f *hgFeedState) bool {
	hp := a.hg.player
	for next := f.index + 1; next < len(f.items); next++ {
		if hp.hgFeedHasSeason(f.items[next].ID) {
			continue
		}
		if f.advanceFromSkip {
			f.advanceEpoch++
		}
		f.advance = false
		f.advanceFromSkip = false
		a.hgShowFeedSeries(f, next, 1, hp.viewing)
		return true
	}
	return false
}

func (a *app) hgContinueFeed(f *hgFeedState) {
	if a.hgAdmitPrefetchedPage(f) {
		return
	}
	if f.advance && !f.stopped && f.err.Kind == hg.ErrKindNone && a.hg.top() == f.page {
		if a.hgAdvanceQueuedFeed(f) {
			return
		}
		if f.hasMore {
			if !a.hgApplyPrefetchedPage(f) {
				a.hgFetchFeedPage()
			}
			return
		}
		f.advance = false
		f.advanceFromSkip = false
		f.manualGeneration = 0
		a.toast = "频道已无更多短剧"
	}
	if !f.stopped && f.err.Kind == hg.ErrKindNone && len(f.items)-f.index-1 < hgFeedFetchWater {
		a.hgFetchFeedPage()
	}
	a.hgPrewarmFeed(f)
}

func (f *hgFeedState) clearPagePrefetch() {
	f.discover = nil
	f.prefetch = nil
	f.prefetching = false
	f.resetPrefetchBoundary()
}

func (f *hgFeedState) resetPrefetchBoundary() {
	if f.prefetchTimer != nil {
		f.prefetchTimer.Stop()
		f.prefetchTimer = nil
	}
	f.prefetchLowWaterAt = time.Time{}
}

func (a *app) hgApplyPrefetchedPage(f *hgFeedState) bool {
	if len(f.prefetch) == 0 {
		return false
	}
	staged := f.prefetch[0]
	f.prefetch = slices.Delete(f.prefetch, 0, 1)
	if len(f.prefetch) == 0 {
		f.prefetch = nil
	}
	f.resetPrefetchBoundary()
	a.hgApplyFeedPage(f, nil, nil, staged.cursor, staged.page, staged.latency, nil)
	return true
}

func (a *app) hgAdmitPrefetchedPage(f *hgFeedState) bool {
	if f.err.Kind != hg.ErrKindNone {
		return false
	}
	remaining := len(f.items) - f.index - 1
	if f.prefetchLowWaterAt.IsZero() {
		if remaining >= hgFeedLowWater || (len(f.prefetch) == 0 && !f.prefetching) {
			return false
		}
		f.prefetchLowWaterAt = time.Now()
	}
	if len(f.prefetch) == 0 {
		return false
	}
	delay := time.Until(f.prefetchLowWaterAt.Add(f.prefetch[0].latency))
	if remaining == 0 || delay <= 0 {
		return a.hgApplyPrefetchedPage(f)
	}
	if f.prefetchTimer == nil {
		boundary := f.prefetchLowWaterAt
		f.prefetchTimer = time.AfterFunc(delay, func() {
			a.post(func() {
				if a.hgActiveFeed() == f && f.ctx.Err() == nil && f.err.Kind == hg.ErrKindNone && f.prefetchLowWaterAt == boundary {
					a.hgApplyPrefetchedPage(f)
				}
			})
		})
	}
	return false
}

func (a *app) hgStepSeries(delta int) {
	f := a.hgActiveFeed()
	if f == nil || delta == 0 || a.hg.top() != f.page || time.Since(f.lastNav) < hgFeedNavDebounce {
		return
	}
	next := f.index + 1
	if delta < 0 {
		next = f.index - 1
	}
	if next < 0 || (next >= len(f.items) && (f.advance || f.stopped || !f.hasMore)) {
		return
	}
	f.lastNav = time.Now()
	f.advance = false
	f.advanceFromSkip = false
	f.failures = 0
	f.manualGeneration = f.generation
	if next < len(f.items) {
		f.stopped = false
		a.hgShowFeedSeries(f, next, delta, false)
	} else {
		f.advance = true
		f.advanceFromSkip = false
		a.hgContinueFeed(f)
	}
}

func (a *app) hgNavigatePlayer(delta int) {
	if a.hgActiveFeed() == nil {
		a.hgStepEpisode(delta)
		return
	}
	hp := a.hg.player
	if hp.viewing {
		a.hgStepEpisode(delta)
		return
	}
	if hp.drawerOpen || hp.qualityOpen || hp.speedOpen || hp.volumeOpen || hp.dmSettingsOpen {
		return
	}
	a.hgStepSeries(delta)
}

func (a *app) hgEnterViewing(hp *hgPlayer) {
	f := hp.feed
	if f == nil || hp.viewing || a.hg.player != hp || a.hg.top() != f.page || len(hp.episodes) == 0 {
		return
	}
	if f.refresh != nil {
		f.refresh.cancel()
		f.refresh = nil
	}
	f.advance = false
	f.advanceFromSkip = false
	a.hg.forYouOpen = false
	hp.viewing = true
	hp.drawerOpen = false
	hp.qualityOpen, hp.speedOpen, hp.volumeOpen, hp.dmSettingsOpen = false, false, false, false
	hp.hud = hgStageHUD{}
	if !a.hgViewingHintSeen {
		a.hgViewingHintSeen = true
		a.toast = "滚轮/方向键切换剧集，点左上角退出可换剧"
	}
}

func (a *app) hgExitViewing() bool {
	if !a.hgPlaying() || a.hg.player == nil || !a.hg.player.viewing {
		return false
	}
	hp := a.hg.player
	hp.viewing, hp.seasonAdvance, hp.skipUnavailable = false, false, false
	hp.drawerOpen = false
	hp.qualityOpen, hp.speedOpen, hp.volumeOpen, hp.dmSettingsOpen = false, false, false, false
	hp.feed.advance = false
	hp.feed.advanceFromSkip = false
	hp.feed.lastNav = time.Time{}
	hp.hud = hgStageHUD{}
	if a.theater || a.fullScreen() {
		a.setFullScreen(false)
	}
	a.hgSaveFeedSnapshot(hp.feed)
	return true
}

func (a *app) hgShowFeedSeries(f *hgFeedState, next, delta int, skipUnavailable bool) {
	h := a.hg
	outgoing := h.player
	series := f.items[next]
	restoring := f.resumeSeries.ID != ""
	if restoring {
		series, f.resumeSeries = f.resumeSeries, hg.Series{}
	}
	prefs := hgFeedSignalSnapshot{prefs: a.hgReadFeedPreferences()}
	if next > f.shown && f.rememberIfBlocked(series, prefs) {
		delete(f.reasons, series.ID)
		delete(f.seen, f.items[next].ID)
		f.items = append(f.items[:next], f.items[next+1:]...)
		if next < f.retained {
			f.retained--
		}
		f.advance = delta > 0
		f.advanceFromSkip = f.advance
		a.post(func() {
			if a.hgActiveFeed() == f {
				a.hgContinueFeed(f)
			}
		})
		return
	}
	if f.manualGeneration == f.generation && !outgoing.finished && outgoing.errInfo.Kind == hg.ErrKindNone &&
		!outgoing.loading && outgoing.pl.vp != nil && outgoing.pl.vp.Err() == nil && outgoing.feedWatch > 0 && outgoing.feedWatch < 5*time.Second {
		a.hgNoteFeedSkip(outgoing.series)
	}
	f.manualGeneration = 0
	f.index = next
	if next >= f.retained {
		f.retained = 0
	}
	f.shown = max(next, f.shown)
	if !f.traceShown {
		f.traceShown = true
		hgTracef("stage=feed-first-series elapsed=%s index=%d series=%s", hgTraceDur(f.traceStart), next, series.ID)
	}
	if drop := f.index - hgFeedBackBuffer; drop > 0 {
		for _, item := range f.items[:drop] {
			delete(f.reasons, item.ID)
		}
		f.items = append([]hg.Series(nil), f.items[drop:]...)
		f.offset += drop
		f.index -= drop
		f.shown -= drop
		f.retained = max(0, f.retained-drop)
	}
	quality := outgoing.quality
	warm := f.takeWarm(series.ID, quality)
	a.hgReleaseActivePlayer()
	hp := a.hgInitPlayer(f.page, series, nil, 0, quality, f)
	hp.viewing = outgoing.viewing
	hp.skipUnavailable = skipUnavailable
	if !restoring {
		a.hgSaveFeedSnapshot(f)
	}
	hgTracef("stage=feed-player-init elapsed=%s series=%s", hgTraceDur(f.traceStart), series.ID)
	hp.drawerInit = true
	if warm != nil {
		hp.episodes = warm.episodes
		hp.epIdx = hgFeedResumeIndex(h, series.ID, warm.episodes)
		if ep, ok := hp.currentEpisode(); ok && warm.episode == ep.ID {
			hp.feedWarm = warm
		} else {
			stopHGFeedWarm(warm)
		}
		f.page.episodes = hp.episodes
	}
	if outgoing.series.ID != "" {
		a.slides++
		a.slide = &slide{n: a.slides, from: outgoing.coverOf(outgoing.epIdx), to: hp.epKey(hp.epIdx), dir: delta}
	}
	a.hgStartPlayer(hp)
	a.hgContinueFeed(f)
}

func hgFeedResumeIndex(h *hgApp, series string, eps []hg.Episode) int {
	if entry, ok := hgMergedProgress(h, series); ok {
		return hgResumeEpisodeIndex(eps, entry)
	}
	return 0
}

func (a *app) hgPrewarmFeed(f *hgFeedState) {
	if f.refresh != nil || f.stopped || f.err.Kind != hg.ErrKindNone || f.index < 0 || f.index+1 >= len(f.items) ||
		a.hg.top() != f.page || a.hg.player == nil || a.hg.svc == nil {
		return
	}
	h := a.hg
	quality, svc := h.player.quality, h.svc
	desired := make(map[string]bool, hgFeedPrewarmAhead)
	nextSeries := make([]hg.Series, 0, hgFeedPrewarmAhead)
	for next := f.index + 1; next < len(f.items) && len(nextSeries) < hgFeedPrewarmAhead; next++ {
		candidate := f.items[next]
		if candidate.ID == "" || candidate.IsUpcoming() || desired[candidate.ID] {
			continue
		}
		desired[candidate.ID] = true
		nextSeries = append(nextSeries, candidate)
	}
	f.keepWarms(desired, quality)
	for _, candidate := range nextSeries {
		if f.warmFor(candidate.ID, quality) != nil {
			continue
		}
		a.startHGFeedWarm(f, candidate, quality, svc)
	}
}

func (a *app) startHGFeedWarm(f *hgFeedState, series hg.Series, quality string, svc hg.Service) {
	h := a.hg
	ctx, cancel := context.WithTimeout(f.ctx, hgRequestTimeout)
	warm := &hgFeedWarm{series: series.ID, quality: quality, cancel: cancel,
		listReady: make(chan struct{}), resolved: make(chan struct{})}
	f.warms = append(f.warms, warm)
	progress, _ := hgMergedProgress(h, series.ID)
	go func() {
		defer cancel()
		start := time.Now()
		eps, err := svc.ListEpisodes(ctx, series.ID)
		listDur := hgTraceDur(start)
		var ep hg.Episode
		var pb hg.Playback
		var resolveDur time.Duration
		if err == nil && len(eps) > 0 {
			ep = eps[hgResumeEpisodeIndex(eps, progress)]
			warm.episodes, warm.episode = eps, ep.ID
		}
		warm.expires = time.Now().Add(hgFeedWarmTTL)
		close(warm.listReady)
		if len(warm.episodes) > 0 {
			resolveStart := time.Now()
			pb, err = svc.ResolvePlayback(ctx, ep.ID)
			resolveDur = hgTraceDur(resolveStart)
		}
		if err == nil {
			err = ctx.Err()
		}
		if err == nil && len(pb.Streams) > 0 && !hg.IsExpired(pb, time.Now()) {
			warm.playback = &pb
		}
		close(warm.resolved)
		hgTracef("stage=feed-warm series=%s episode=%s list=%s resolve=%s total=%s err=%v",
			series.ID, ep.ID, listDur, resolveDur, hgTraceDur(start), err)
		a.post(func() {
			if a.hgActiveFeed() != f || !f.ownsWarm(warm) {
				return
			}
			warm.timer = time.AfterFunc(time.Until(warm.expires), func() {
				a.post(func() {
					if a.hgActiveFeed() == f && f.ownsWarm(warm) {
						f.dropWarm(warm.series)
					}
				})
			})
		})
	}()
}

var hgNoFeedSource = errors.New("hg: 没有可用的播放流地址")

type hgForegroundResult struct {
	stage, series, episode string
	generation             uint64
	loadGen                int
	err                    error
}

func hgFeedError(err error) hg.ErrorInfo {
	info := hg.ClassifyError(err)
	if info.Kind == hg.ErrKindOther {
		info.Message = "红果请求或播放失败，请重试"
	}
	info.Retryable = true
	return info
}

func hgFeedTerminal(err error) bool {
	switch hg.ClassifyError(err).Kind {
	case hg.ErrKindAnonymousLimited, hg.ErrKindDeviceRejected, hg.ErrKindSignerUnavailable, hg.ErrKindRateLimited, hg.ErrKindCodecUnsupported:
		return true
	}
	return false
}

func (a *app) hgConsumeForeground(hp *hgPlayer, result hgForegroundResult) {
	f := a.hgActiveFeed()
	if f == nil || a.hg.player != hp || f.generation != result.generation || hp.loadGen != result.loadGen || hp.series.ID != result.series || f.stopped || errors.Is(result.err, context.Canceled) {
		return
	}
	if ep, _ := hp.currentEpisode(); ep.ID != result.episode {
		return
	}
	if hp.feedResultGen == hp.loadGen+1 {
		return
	}
	hp.feedResultGen = hp.loadGen + 1
	info := hgFeedError(result.err)
	if result.stage == "episodes" && result.err == nil || errors.Is(result.err, hgNoFeedSource) {
		info = hg.ErrorInfo{Kind: hg.ErrKindContentUnavailable, Message: "本剧暂无可播放内容", Retryable: true}
	}
	f.failures++
	if (hp.viewing && !hp.skipUnavailable) || info.Kind != hg.ErrKindContentUnavailable || f.failures >= hgFeedMaxFailures {
		f.stopped = true
		f.advance = false
		f.advanceFromSkip = false
		f.manualGeneration = 0
		f.clearWarm()
		hp.errInfo = info
		return
	}
	hp.errInfo = info
	a.toast = "已跳过：" + hp.series.Title + " · " + info.Message
	f.advance = true
	f.advanceFromSkip = false
	a.hgContinueFeed(f)
}

func (a *app) hgRetryFeed() {
	f := a.hgActiveFeed()
	if f == nil {
		return
	}
	if f.err.Kind != hg.ErrKindNone {
		f.err = hg.ErrorInfo{}
		f.emptyPages = 0
		if !f.stopped {
			if !a.hgApplyPrefetchedPage(f) {
				a.hgFetchFeedPage()
			}
			return
		}
	}
	if hp := a.hg.player; hp.seasonAdvance && hp.seasonsErr != nil {
		hp.skipUnavailable = false
		f.stopped = false
		hp.errInfo = hg.ErrorInfo{}
		a.hgFetchPlayerSeasons(hp)
		return
	}
	f.stopped, f.advance, f.failures, f.advanceFromSkip = false, false, 0, false
	a.hgRetryPlayback()
}

func (a *app) hgFinishFeedSeason(hp *hgPlayer) {
	f := hp.feed
	if f == nil || a.hgActiveFeed() != f || a.hg.player != hp || a.hg.top() != f.page || !hp.viewing || !hp.seasonAdvance || hp.seasonsLoading {
		return
	}
	if hp.seasonsErr != nil {
		f.stopped = true
		f.clearWarm()
		hp.errInfo = hgFeedError(hp.seasonsErr)
		return
	}
	hp.seasonAdvance = false
	if hp.seasonAutoPlay && !a.hgReadFeedPreferences().AutoPlay {
		return
	}
	for i, season := range hp.seasons {
		if season.SeriesID == hp.series.ID {
			for _, next := range hp.seasons[i+1:] {
				if next.SeriesID == "" || next.SeriesID == hp.series.ID || next.IsUpcoming() {
					continue
				}
				f.seen[next.SeriesID] = true
				for index := f.shown + 1; index < len(f.items); index++ {
					if f.items[index].ID == next.SeriesID {
						f.items = slices.Delete(f.items, index, index+1)
						if index < f.retained {
							f.retained--
						}
						break
					}
				}
				f.clearWarm()
				hp.firstFromStart = true
				a.hgPlayerSwitchSeason(next)
				return
			}
			break
		}
	}
	f.advance = true
	f.advanceFromSkip = false
	a.hgContinueFeed(f)
}
