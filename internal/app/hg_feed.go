package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"douyin/internal/hg"
)

const (
	hgFeedBackBuffer  = 12
	hgFeedLowWater    = 3
	hgFeedMaxEmpty    = 3
	hgFeedMaxFailures = 3
	hgFeedWarmTTL     = 2 * time.Minute
)

type hgFeedState struct {
	channel                            string
	generation                         uint64
	ctx                                context.Context
	cancel                             context.CancelFunc
	page                               *hgPage
	items                              []hg.Series
	seen                               map[string]bool
	cursors                            map[string]bool
	index, shown, offset               int
	cursor                             string
	hasMore, loading, advance, stopped bool
	err                                hg.ErrorInfo
	failures                           int
	emptyPages                         int
	lastNav                            time.Time
	manualGeneration                   uint64
	warm                               *hgFeedWarm
	reasons                            map[string]string
}

type hgFeedWarm struct {
	series, episode, quality string
	cancel                   context.CancelFunc
	episodes                 []hg.Episode
	playback                 *hg.Playback
	expires                  time.Time
	timer                    *time.Timer
}

func (f *hgFeedState) clearWarm() {
	if f.warm != nil {
		f.warm.cancel()
		if f.warm.timer != nil {
			f.warm.timer.Stop()
		}
		f.warm = nil
	}
}

func (a *app) hgActiveFeed() *hgFeedState {
	if a.hg == nil || a.hg.player == nil {
		return nil
	}
	return a.hg.player.feed
}

func (a *app) hgEnsureFeed(channel string) {
	if channel == "" {
		channel = "推荐"
	}
	h := a.ensureHG()
	old := a.hgActiveFeed()
	if old != nil && old.channel == channel {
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
		a.hgReleaseActivePlayer()
	} else {
		a.hgStopPlayer()
		page = &hgPage{}
		h.stack = append(h.stack, page)
	}
	*page = hgPage{kind: hgPagePlayer, title: channel}
	ctx, cancel := context.WithCancel(context.Background())
	f := &hgFeedState{channel: channel, generation: generation, page: page, ctx: ctx, cancel: cancel,
		seen: make(map[string]bool), cursors: map[string]bool{"": true}, reasons: make(map[string]string),
		index: -1, shown: -1, hasMore: true, advance: true}
	h.player = &hgPlayer{feed: f, quality: quality, drawerInit: true}
	a.hgFetchFeedPage()
}

func (a *app) hgFetchFeedPage() {
	f := a.hgActiveFeed()
	if f == nil || f.loading || !f.hasMore || f.stopped {
		return
	}
	h := a.hg
	if h.svc == nil {
		f.err = hg.ErrorInfo{Kind: hg.ErrKindOther, Message: "红果服务不可用", Retryable: true}
		return
	}
	f.loading = true
	svc, cursor := h.svc, f.cursor
	signals := a.hgFeedSignals()
	go func() {
		ctx, cancel := context.WithTimeout(f.ctx, hgRequestTimeout)
		defer cancel()
		page, err := svc.Discover(ctx, f.channel, cursor)
		if err == nil {
			signals.enrich(ctx, svc, page.Items)
		}
		a.post(func() {
			if a.hgActiveFeed() != f || f.ctx.Err() != nil {
				return
			}
			f.loading = false
			if err != nil {
				f.err = hgFeedError(err)
				f.emptyPages = 0
				f.clearWarm()
				return
			}
			current := a.hgFeedSignals()
			for id, metadata := range signals.metadata {
				if len(current.metadata[id].Tags) == 0 {
					current.metadata[id] = metadata
				}
			}
			added := 0
			for _, series := range page.Items {
				if series.ID == "" || f.seen[series.ID] {
					continue
				}
				f.seen[series.ID] = true
				if current.blocked(series) {
					continue
				}
				f.items = append(f.items, series)
				added++
			}
			f.hasMore = page.HasMore && !f.cursors[page.Cursor]
			if f.hasMore {
				f.cursor = page.Cursor
				f.cursors[page.Cursor] = true
			}
			if added == 0 {
				f.emptyPages++
				if f.hasMore && f.emptyPages >= hgFeedMaxEmpty {
					f.err = hg.ErrorInfo{Kind: hg.ErrKindOther, Message: "连续多页没有可推荐的剧", Retryable: true}
					return
				}
			} else {
				f.emptyPages = 0
				current.rank(f.items[f.shown+1:], f.offset+f.shown+1, f.reasons)
			}
			a.hgContinueFeed(f)
		})
	}()
}

func (a *app) hgContinueFeed(f *hgFeedState) {
	if f.advance && !f.stopped && f.err.Kind == hg.ErrKindNone && a.hg.top() == f.page {
		if f.index+1 < len(f.items) {
			f.advance = false
			a.hgShowFeedSeries(f, f.index+1, 1)
			return
		}
		if !f.hasMore {
			f.advance = false
			f.manualGeneration = 0
			a.toast = "频道已无更多短剧"
		}
	}
	if !f.stopped && f.err.Kind == hg.ErrKindNone && len(f.items)-f.index-1 < hgFeedLowWater {
		a.hgFetchFeedPage()
	}
	a.hgPrewarmFeed(f)
}

func (a *app) hgStepSeries(delta int) {
	f := a.hgActiveFeed()
	if f == nil || delta == 0 || a.hg.top() != f.page || time.Since(f.lastNav) < 400*time.Millisecond {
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
	f.failures = 0
	f.manualGeneration = f.generation
	if next < len(f.items) {
		f.stopped = false
		a.hgShowFeedSeries(f, next, delta)
	} else {
		f.advance = true
		a.hgContinueFeed(f)
	}
}

func (a *app) hgNavigatePlayer(delta int) {
	if a.hgActiveFeed() == nil {
		a.hgStepEpisode(delta)
		return
	}
	hp := a.hg.player
	if hp.drawerOpen || hp.qualityOpen || hp.speedOpen || hp.volumeOpen || hp.dmSettingsOpen {
		return
	}
	a.hgStepSeries(delta)
}

func (a *app) hgShowFeedSeries(f *hgFeedState, next, delta int) {
	h := a.hg
	outgoing := h.player
	series := f.items[next]
	prefs := hgFeedSignalSnapshot{prefs: a.hgReadFeedPreferences()}
	if next > f.shown && prefs.blocked(series) {
		delete(f.reasons, series.ID)
		f.items = append(f.items[:next], f.items[next+1:]...)
		f.advance = delta > 0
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
	f.shown = max(next, f.shown)
	if drop := f.index - hgFeedBackBuffer; drop > 0 {
		for _, item := range f.items[:drop] {
			delete(f.reasons, item.ID)
		}
		f.items = append([]hg.Series(nil), f.items[drop:]...)
		f.offset += drop
		f.index -= drop
		f.shown -= drop
	}
	quality := outgoing.quality
	warm := f.warm
	f.clearWarm()
	a.hgReleaseActivePlayer()
	hp := a.hgInitPlayer(f.page, series, nil, 0, quality, f)
	hp.drawerInit = true
	if warm != nil && warm.series == series.ID && warm.quality == quality && time.Now().Before(warm.expires) {
		hp.episodes = warm.episodes
		hp.epIdx = hgFeedResumeIndex(h, series.ID, warm.episodes)
		if ep, ok := hp.currentEpisode(); ok && warm.episode == ep.ID && warm.playback != nil && !hg.IsExpired(*warm.playback, time.Now()) {
			hp.prefetchEpID, hp.prefetchPB = ep.ID, warm.playback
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
	if f.stopped || f.err.Kind != hg.ErrKindNone || f.index < 0 || f.index+1 >= len(f.items) || a.hg.top() != f.page || a.hg.player.feedWatch == 0 || a.hg.svc == nil {
		return
	}
	h := a.hg
	series, quality, svc := f.items[f.index+1], h.player.quality, h.svc
	if f.warm != nil && f.warm.series == series.ID && f.warm.quality == quality {
		return
	}
	f.clearWarm()
	if series.IsUpcoming() {
		return
	}
	ctx, cancel := context.WithTimeout(f.ctx, hgRequestTimeout)
	warm := &hgFeedWarm{series: series.ID, quality: quality, cancel: cancel}
	f.warm = warm
	progress, _ := hgMergedProgress(h, series.ID)
	go func() {
		defer cancel()
		eps, err := svc.ListEpisodes(ctx, series.ID)
		var ep hg.Episode
		var pb hg.Playback
		if err == nil && len(eps) > 0 {
			ep = eps[hgResumeEpisodeIndex(eps, progress)]
			pb, err = svc.ResolvePlayback(ctx, ep.ID)
		}
		if err == nil {
			err = ctx.Err()
		}
		a.post(func() {
			if a.hgActiveFeed() != f || f.warm != warm {
				return
			}
			warm.episodes, warm.episode, warm.expires = eps, ep.ID, time.Now().Add(hgFeedWarmTTL)
			if err == nil && len(pb.Streams) > 0 && !hg.IsExpired(pb, time.Now()) {
				warm.playback = &pb
			}
			warm.timer = time.AfterFunc(hgFeedWarmTTL, func() {
				a.post(func() {
					if a.hgActiveFeed() == f && f.warm == warm {
						f.clearWarm()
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
	if info.Kind != hg.ErrKindContentUnavailable || f.failures >= hgFeedMaxFailures {
		f.stopped = true
		f.advance = false
		f.manualGeneration = 0
		f.clearWarm()
		hp.errInfo = info
		return
	}
	hp.errInfo = info
	a.toast = "已跳过：" + hp.series.Title + " · " + info.Message
	f.advance = true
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
			a.hgFetchFeedPage()
			return
		}
	}
	if hp := a.hg.player; hp.finished && hp.seasonsErr != nil {
		f.stopped = false
		hp.errInfo = hg.ErrorInfo{}
		hp.feedEOF = true
		a.hgFetchPlayerSeasons(hp)
		return
	}
	f.stopped, f.advance, f.failures = false, false, 0
	a.hgRetryPlayback()
}

func (a *app) hgFinishFeedSeason(hp *hgPlayer) {
	f := hp.feed
	if f == nil || a.hgActiveFeed() != f || a.hg.player != hp || a.hg.top() != f.page || !hp.finished || !hp.feedEOF || hp.seasonsLoading {
		return
	}
	hp.feedEOF = false
	if !a.hgReadFeedPreferences().AutoPlay {
		return
	}
	if hp.seasonsErr != nil {
		f.stopped = true
		f.clearWarm()
		hp.errInfo = hgFeedError(hp.seasonsErr)
		return
	}
	for i, season := range hp.seasons {
		if season.SeriesID == hp.series.ID && i+1 < len(hp.seasons) {
			next := hp.seasons[i+1]
			if next.IsUpcoming() {
				a.toast = "下一季暂未上线"
				return
			}
			if next.SeriesID != "" && next.SeriesID != hp.series.ID {
				f.seen[next.SeriesID] = true
				for index := f.shown + 1; index < len(f.items); index++ {
					if f.items[index].ID == next.SeriesID {
						f.items = slices.Delete(f.items, index, index+1)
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
	a.hgContinueFeed(f)
}
