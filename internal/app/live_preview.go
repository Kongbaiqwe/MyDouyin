package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// isLivePreview keeps mixed Douyin feeds separate from explicitly opened rooms.
func (a *app) isLivePreview(p *page, s *slot) bool {
	return a.mode == modeDouyin && s.v.Live != nil && !p.isLiveOnly()
}

func (a *app) enterLiveRoomFromPreview(p *page, s *slot) {
	if a.cur() != p || !p.plays() || p.idx >= len(p.list) || p.list[p.idx] != s || !a.isLivePreview(p, s) {
		return
	}
	// Room refreshes update this copy, leaving the feed card as it was served.
	v := s.v
	live := *v.Live
	v.Live = &live
	a.notes, a.dms = nil, nil
	a.open(&page{title: "直播间", liveOnly: true, done: true, list: []*slot{{v: v}}})
}

func (a *app) livePreview(c *ui.Context, p *page, s *slot) {
	cover := s.v.Poster
	if cover == "" {
		cover = s.v.Cover
	}
	title := s.v.Desc
	if strings.TrimSpace(title) == "" {
		title = "直播间"
	}
	ui.Column(c.Key("live-preview")).Fill().Background(vid.bg).Children(func() {
		picture := ui.Box(c.Key("live-preview-cover")).Grow(1).MinHeight(0).Background(ui.RGB(0, 0, 0))
		picture.Children(func() {
			a.playbackCover(c, a.img.get(cover), ui.Contain)
			a.slideIn(c, s, cover, a.img, picture.Bounds().H)
			if a.theater && !a.fullScreen() {
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(theaterDragH).DragWindow()
			}
		})
		ui.Row(c).Padding(12, 16, 12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, "直播预览 · "+livePreviewViewers(s)).FontSize(12).TextColor(vid.muted).SingleLine()
				ui.Text(c, title).FontSize(17).FontWeight(600).TextColor(white).MaxLines(2)
			})
			if chip(c.Key("skip-live"), "跳过直播", false).FocusRing(true).Clicked() {
				a.enableSkipLive()
			}
			if ui.PrimaryButton(c.Key("enter-live-room"), "进入直播间").Clicked() {
				a.enterLiveRoomFromPreview(p, s)
			}
		})
	})
}

func livePreviewViewers(s *slot) string {
	if count := strings.TrimSpace(s.v.Live.Viewers); count != "" {
		return count + " 人在看"
	}
	return "观看人数暂不可用"
}

func (a *app) enableSkipLive() {
	a.setSkipLive(true)
	a.toast = "已开启跳过直播，可在「设置 → 播放」关闭"
}
