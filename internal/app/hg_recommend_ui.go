package app

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// Parking detaches the feed while a detail/ordinary player or another mode is
// shown. A late page/warm callback cannot mutate the detached controller.
func (a *app) hgParkRecommendation() {
	h := a.hg
	f := a.hgActiveFeed()
	if f == nil || h.top() != f.page {
		return
	}
	h.forYouOpen = false
	h.parkedFeed = h.player
	f.cancel()
	f.clearWarm()
	f.refresh = nil
	f.loading = false
	f.clearPagePrefetch()
	// A canceled page has not committed its cursor; resume may fetch it again.
	a.hgReleaseActivePlayer()
	h.parkedFeed.listLoading = false
	h.parkedFeed.seasonsLoading = false
}

func (a *app) hgResumeRecommendation() {
	h := a.hg
	hp := h.parkedFeed
	if hp == nil || h.top() != hp.feed.page || h.player != nil {
		return
	}
	if h.feedScopeDirty {
		f := hp.feed
		hgResetFeed(f, hgFeedScopeChannel(a.hgFeedScope))
		h.player, h.parkedFeed = &hgPlayer{feed: f, quality: hp.quality, drawerInit: true}, nil
		h.feedScopeDirty = false
		a.hgFetchFeedPage()
		return
	}
	f := *hp.feed // new identity; callbacks for the canceled generation stay stale
	f.generation++
	f.ctx, f.cancelContext = context.WithCancel(context.Background())
	hp.feed = &f
	h.player, h.parkedFeed = hp, nil
	a.hgContinueFeed(&f)
}

func (a *app) hgRefreshRecommendation() {
	h := a.hg
	f := a.hgActiveFeed()
	channel := hgDiscoverChannels[0]
	if f != nil && h.top() == f.page {
		channel = f.channel
	}
	h.forYouOpen = false
	a.hgStartFeed(channel, true)
}

func (a *app) hgRetryRecommendation() {
	if f := a.hgActiveFeed(); f != nil && (f.err.Kind != hg.ErrKindNone || f.stopped) {
		a.hgRetryFeed()
	}
}

func (a *app) hgDiscoverView(c *ui.Context, h *hgApp) {
	if a.hgActiveFeed() == nil {
		a.hgEnsureFeed("")
	}
	f := a.hgActiveFeed()
	if f == nil {
		return
	}
	hp := h.player
	left, right := a.windowButtonsInset(c, 12)
	ui.Box(c.Key("hg-recommend-stage")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		ui.Column(c.Key("hg-recommend-column")).Fill().Children(func() {
			ui.Row(c.Key("hg-feed-strip")).MinHeight(40).Padding(4, right, 4, left).Gap(8).AlignItems(ui.Center).Background(pal.raised).Children(func() {
				if a.theater && !a.fullScreen() && right > 12 {
					ui.Box(c.Key("hg-feed-caption-backdrop")).Absolute().Top(0).Right(0).Bottom(0).Width(right).Background(darkPal.raised).PassThrough()
				}
				if a.theater && !a.fullScreen() {
					if iconButton(c.Key("hg-feed-exit"), iconBack, 18, pal.muted, "退出沉浸播放").Clicked() {
						a.setFullScreen(false)
					}
				}
				ui.ScrollHorizontal(c.Key("hg-feed-channels")).Height(30 + barGutter).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
					for _, ch := range hgDiscoverChannels {
						if a.hgPill(c, "hg-feed-channel:"+ch, ch, f.channel == ch) {
							if ch == hgDiscoverChannels[0] {
								h.forYouOpen = false
								a.hgStartFeed(ch, true)
							} else if f.channel != ch {
								h.forYouOpen = false
								a.hgEnsureFeed(ch)
							}
						}
					}
				})
				if f.refresh != nil {
					ui.Text(c, tl("正在刷新…")).FontSize(12).TextColor(pal.muted).SingleLine()
				} else if f.loading {
					label := "正在预载后续…"
					if f.index+1 >= len(f.items) {
						label = "正在加载下一部…"
					}
					ui.Text(c, tl(label)).FontSize(12).TextColor(pal.muted).SingleLine()
				}
				if a.hgPill(c, "hg-feed-for-you", "猜你喜欢", h.forYouOpen) {
					h.forYouOpen = !h.forYouOpen
				}
			})
			if hp.series.ID != "" {
				ui.Row(c.Key("hg-feed-meta")).Padding(5, 12).AlignItems(ui.Center).Gap(10).Background(pal.raised).Children(func() {
					if a.hgPill(c, "hg-feed-detail", hgFirstNonEmpty(hp.series.Title, "剧集详情"), false) {
						a.hgOpenDetail(hp.series)
					}
					if len(hp.episodes) > 0 {
						ui.Text(c, tl(fmt.Sprintf("第 %d 集 / %d 集", hp.episodeNumber(hp.epIdx), max(len(hp.episodes), hp.series.EpisodeCount)))).FontSize(12).TextColor(pal.muted).SingleLine()
					}
					if f.index >= 0 && !hgFeedPersonalizationOff(a.hgUIPreferences()) {
						if reason := f.reasons[hp.series.ID]; reason != "" {
							ui.Text(c, tl(reason)).FontSize(12).TextColor(pal.accent).SingleLine()
						}
					}
					ui.Spacer(c)
					ui.Text(c, tl("滚轮 / ↑ ↓ 切剧")).FontSize(12).TextColor(pal.muted).SingleLine()
				})
				if hp.series.Abstract != "" {
					ui.Text(c, hp.series.Abstract).Padding(0, 12, 6, 12).FontSize(12).TextColor(pal.muted).MaxLines(1).Background(pal.raised)
				}
			}
			if f.err.Kind != hg.ErrKindNone {
				ui.Column(c.Key("hg-feed-error")).Padding(8, 12).Background(pal.raised).Children(func() {
					a.hgErrorBanner(c, "feed", f.err, a.hgRetryFeed)
				})
			}
			if hp.series.ID == "" {
				ui.Column(c.Key("hg-feed-empty")).Grow(1).Center().Background(ui.RGB(0, 0, 0)).Children(func() {
					text := "等待推荐内容…"
					if !f.hasMore {
						text = "这个频道暂无可推荐短剧"
					}
					if f.err.Kind == hg.ErrKindNone {
						ui.Text(c, tl(text)).FontSize(14).TextColor(white)
					}
				})
				return
			}
			if f.loading {
				label := "正在预载后续…"
				if f.index+1 >= len(f.items) {
					label = "正在加载下一部…"
				}
				ui.Text(c, tl(label)).Padding(2, 12).FontSize(12).TextColor(pal.muted)
			} else if !f.hasMore && f.index+1 >= len(f.items) {
				ui.Text(c, tl("本频道没有更多了")).Padding(2, 12).FontSize(12).TextColor(pal.muted)
			}
			// The shared player uses Contain and retains aspect ratio for portrait
			// video; no search or card grid is mounted behind it.
			if h.player == hp && h.top() == f.page {
				a.hgPlayerView(c, h, f.page)
			}
		})
		if h.forYouOpen {
			a.hgForYouOverlay(c, h, f)
		}
	})
}

func (a *app) hgForYouOverlay(c *ui.Context, h *hgApp, f *hgFeedState) {
	// A modal consumes pointer input over the stage too (otherwise wheel
	// gestures inside this list could reach the feed beneath it).
	ui.DialogBase(c.Key("hg-for-you"), &h.forYouOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.58))
		w, height := c.Size()
		panel.Width(min(w-32, 520)).Height(min(height-48, 460)).Radius(16).Clip().Padding(16).Gap(12).
			Background(pal.popover).Border(1, pal.popoverBd).Label(tl("猜你喜欢"))
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("猜你喜欢")).Grow(1).FontSize(16).FontWeight(700).TextColor(pal.strong)
			if iconButton(c.Key("hg-for-you-close"), iconClose, 16, pal.muted, "关闭猜你喜欢").Clicked() {
				h.forYouOpen = false
			}
		})
		ui.Text(c, tl("从本频道已加载的剧中，按本地偏好选出有匹配依据的候选。")).FontSize(12).TextColor(pal.muted)
		signals := hgFeedSignalSnapshot{prefs: a.hgUIPreferences()}
		ui.Scroll(c.Key("hg-for-you-rows")).Grow(1).Gap(6).Children(func() {
			if hgFeedPersonalizationOff(signals.prefs) {
				ui.Text(c, tl("本地推荐已关闭。可在设置中重新开启。")).FontSize(13).TextColor(pal.muted)
				return
			}
			n := 0
			for _, s := range f.items {
				reason := f.reasons[s.ID]
				if reason == "" || s.IsUpcoming() || signals.blocked(s) {
					continue
				}
				n++
				if ui.Button(c.Key("hg-for-you:"+s.ID), s.Title+" · "+tl(reason)).Clicked() {
					h.forYouOpen = false
					a.hgOpenDetail(s)
				}
			}
			if n == 0 {
				ui.Text(c, tl("暂时没有匹配内容。可在设置中选择喜欢的类型，或继续浏览。")).FontSize(13).TextColor(pal.muted)
			}
		})
	})
}
