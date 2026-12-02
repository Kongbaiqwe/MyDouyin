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

// livePreview draws the preview's only addition over the playing stream:
// who is watching the room and the entry that opens it. The stream itself
// plays on the stage, sound and all, as any short video on the way does;
// no room interaction is connected until 进入直播间. 清屏 leaves the stream
// alone, as it leaves the bar.
func (a *app) livePreview(c *ui.Context, p *page, s *slot) {
	if a.clear {
		return
	}
	ui.Row(c.Key("live-preview")).Absolute().Top(14).Right(14).
		Padding(6, 12).Gap(12).Radius(8).AlignItems(ui.Center).
		Background(ui.RGBA(0, 0, 0, 0.45)).Children(func() {
		ui.Text(c, "直播预览 · "+livePreviewViewers(s)).FontSize(12).TextColor(white).SingleLine()
		if ui.PrimaryButton(c.Key("enter-live-room"), "进入直播间").Clicked() {
			a.enterLiveRoomFromPreview(p, s)
		}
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
