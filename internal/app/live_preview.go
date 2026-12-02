package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// isLivePreview keeps mixed Douyin feeds separate from explicitly opened rooms:
// a live room scrolled onto in any feed but the dedicated 直播 page.
func (a *app) isLivePreview(p *page, s *slot) bool {
	return a.mode == modeDouyin && s.v.Live != nil && !p.isLiveOnly()
}

func (a *app) enterLiveRoomFromPreview(p *page, s *slot) {
	if a.cur() != p || !p.plays() || p.idx >= len(p.list) || p.list[p.idx] != s || !a.isLivePreview(p, s) {
		return
	}
	// The room page is its own slot and page: the stack below it keeps the
	// feed's position and idx, back() releases the room's player and cancels
	// its interaction session, and this copy is what the room refresh mutates,
	// so the feed card stays as it was served. Overlaying the room's chat and
	// gifts on the feed stage instead would bind two players and two session
	// lifecycles to one slot.
	v := s.v
	live := *v.Live
	v.Live = &live
	a.notes, a.dms = nil, nil
	a.open(&page{title: "直播间", liveOnly: true, done: true, list: []*slot{{v: v}}})
}

// tapStage routes a press of the picture: a live preview opens the room,
// as Douyin's web does from its live card ("点击进入直播间"), and any other
// video pauses, as it always has.
func (a *app) tapStage(p *page) {
	if p != nil && p.idx >= 0 && p.idx < len(p.list) && a.isLivePreview(p, p.list[p.idx]) {
		a.enterLiveRoomFromPreview(p, p.list[p.idx])
		return
	}
	a.toggle()
}

// livePreview draws the preview's only addition over the playing stream:
// who is watching the room, top right. A click on the picture opens the
// room; sound, pause and resume are the stage's own bottom bar, as on any
// short video, and no room interaction is connected until the room opens.
// 清屏 leaves the stream alone, as it leaves the bar.
func (a *app) livePreview(c *ui.Context, p *page, s *slot) {
	if a.clear {
		return
	}
	ui.Row(c.Key("live-preview")).Absolute().Top(14).Right(14).
		Padding(6, 12).Radius(8).AlignItems(ui.Center).
		Background(ui.RGBA(0, 0, 0, 0.45)).Children(func() {
		ui.Text(c, "直播预览 · "+livePreviewViewers(s)).FontSize(12).TextColor(white).SingleLine()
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
