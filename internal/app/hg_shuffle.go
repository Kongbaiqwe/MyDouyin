package app

import (
	"math/rand/v2"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

const hgFeedMinFresh = 6

func (a *app) hgFeedEnsure() {
	h := a.hg
	if h.top() != nil {
		return
	}
	if h.feedIdx < len(h.feed) {
		a.hgFeedOpen(h.feed[h.feedIdx])
		return
	}
	if series, ok := a.hgFeedPick(); ok {
		h.feed = append(h.feed, series)
		h.feedIdx = len(h.feed) - 1
		a.hgFeedOpen(series)
	}
}

func (a *app) hgFeedPick() (hg.Series, bool) {
	h := a.hg
	var fresh, watched []hg.Series
	for _, channel := range hgDiscoverChannels {
		for _, series := range h.discoverList(channel).items {
			if h.feedSeen[series.ID] || series.ID == "" || series.IsUpcoming() {
				continue
			}
			if _, ok := hgMergedProgress(h, series.ID); ok {
				watched = append(watched, series)
			} else {
				fresh = append(fresh, series)
			}
		}
	}
	if len(fresh) < hgFeedMinFresh {
		a.hgFeedLoadMore()
	}
	pool := fresh
	if len(pool) == 0 {
		pool = watched
	}
	if len(pool) == 0 {
		if !a.hgFeedLoading() && len(h.feedSeen) > 1 {
			current := ""
			if len(h.feed) > 0 {
				current = h.feed[min(h.feedIdx, len(h.feed)-1)].ID
			}
			h.feedSeen = map[string]bool{current: true}
			return a.hgFeedPick()
		}
		return hg.Series{}, false
	}
	series := pool[rand.IntN(len(pool))]
	h.feedSeen[series.ID] = true
	return series, true
}

func (a *app) hgFeedLoadMore() {
	for _, channel := range hgDiscoverChannels {
		list := a.hg.discoverList(channel)
		switch {
		case list.loading:
			return
		case list.err.Kind != hg.ErrKindNone:
			continue
		case !list.loaded:
			a.hgLoadDiscover(channel, len(list.items) == 0)
			return
		case list.hasMore:
			a.hgLoadDiscover(channel, false)
			return
		}
	}
}

func (a *app) hgFeedLoading() bool {
	for _, channel := range hgDiscoverChannels {
		if a.hg.discoverList(channel).loading {
			return true
		}
	}
	return false
}

func (a *app) hgFeedOpen(series hg.Series) {
	h := a.hg
	a.hgStopPlayer()
	h.closeStackPrefetch()
	h.stack = nil
	a.hgOpenPlayer(series, nil, 0)
	h.player.shuffle = true
}

func (a *app) hgFeedStep(delta int) {
	h := a.hg
	now := time.Now()
	if now.Sub(h.feedNav) < 400*time.Millisecond {
		return
	}
	next := h.feedIdx + delta
	if next < 0 {
		a.indicate("已经是第一部了", "")
		return
	}
	if next >= len(h.feed) {
		series, ok := a.hgFeedPick()
		if !ok {
			a.indicate("正在找更多短剧…", "")
			return
		}
		h.feed = append(h.feed, series)
	}
	h.feedNav = now
	to := h.feed[next]
	hp := h.player
	a.slides++
	a.slide = &slide{n: a.slides, from: hp.coverOf(hp.epIdx), to: to.ID + ":0", dir: delta}
	h.feedIdx = next
	a.hgFeedOpen(to)
}

func (a *app) hgFeedView(c *ui.Context, h *hgApp) {
	ui.Column(c.Key("hg-feed-wait")).Grow(1).Center().Padding(24).Children(func() {
		if !a.hgFeedLoading() {
			for _, channel := range hgDiscoverChannels {
				if list := h.discoverList(channel); list.err.Kind != hg.ErrKindNone {
					a.hgErrorBanner(c, "hg-feed", list.err, func() { a.hgLoadDiscover(channel, len(list.items) == 0) })
					return
				}
			}
			ui.Text(c, "暂无可刷的短剧").FontSize(13).TextColor(pal.faint)
			return
		}
		ui.Text(c, "正在挑短剧…").FontSize(13).TextColor(pal.faint)
	})
}
