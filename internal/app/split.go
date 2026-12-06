package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// 分屏 (#166) shares the window between two modes. The main pane is a.mode
// with everything it has: its pages, search, settings and shortcuts. The side
// pane is a second mode whose state stays as it was when it left the main
// pane (a.hg, a.bili, …), with only its player and a bar shown. Each mode has
// one state, so the two panes are always two modes, and opening the side's
// mode in the main pane swaps them.
//
// The side holds the long-video modes alone. 抖音 and TikTok share a.pages,
// a.paused and the live room, which isShortVideo ties to a.mode, so they
// play in the main pane only.
type splitState struct {
	on        bool
	side      appMode // the mode beside the main pane; modeNone while nothing is
	sideMuted bool    // the side pane's 静音; the main pane's is a.muted
	vertical  bool    // 上下 rather than 左右
	percent   float32 // the main pane's share of the room, 0 for half
	zoomed    bool    // the side pane fills the window until 退出全屏 or Escape
	search    bool    // the main pane's search box takes the focus next frame
	prev      appMode // the mode the main pane showed before a.mode
}

// modeNone is no mode: the side pane before one is put there.
const modeNone appMode = 255

// sideable reports whether m can play in the side pane.
func sideable(m appMode) bool {
	switch m {
	case modeHongguo, modeBili, modeYouTube:
		return true
	}
	return false
}

// sound is the gain and the mute m's player plays at: the window's volume,
// and the mute of the pane m shows in.
func (a *app) sound(m appMode) (float64, bool) {
	muted := a.muted
	if a.split.on && m == a.split.side {
		muted = a.split.sideMuted
	}
	if muted {
		return 0, true
	}
	return a.volume, false
}

// roomSize is the room the main pane's mode lays out in: the window's, less
// the side pane's while 分屏 shows both. Dialogs over the whole window keep
// c.Size.
func (a *app) roomSize(c *ui.Context) (float32, float32) {
	w, h := c.Size()
	if !a.split.on || a.split.zoomed {
		return w, h
	}
	share := a.split.percent / 100
	if share <= 0 {
		share = 0.5
	}
	if a.split.vertical {
		return w, h * share
	}
	return w * share, h
}

// redrawerMode has m's player choose again whether its drawer starts open,
// as it does for the room it first shows in: m has just moved to a pane of
// another size.
func (a *app) redrawerMode(m appMode) {
	switch {
	case m == modeHongguo && a.hg != nil && a.hg.player != nil:
		a.hg.player.drawerInit = false
	case m == modeBili && a.bili != nil:
		if a.bili.player != nil {
			a.bili.player.drawerInit = false
		}
		if a.bili.live != nil {
			a.bili.live.drawerInit = false
		}
	case m == modeYouTube && a.yt != nil && a.yt.player != nil:
		a.yt.player.drawerInit = false
	}
}

// dropPicture hides the picture of m's player in the pane it shows in.
func (a *app) dropPicture(m appMode) {
	s := &a.mainVideo
	if a.split.on && m == a.split.side {
		s = &a.splitVideo
	}
	s.hide()
	s.player = nil
}

// splitOpen turns 分屏 on. What plays in a long-video mode moves to the side
// and plays on; otherwise the main pane stays as it is (#217) and the side
// takes the long-video mode shown last, which opens again where it was.
func (a *app) splitOpen() {
	if a.split.on {
		return
	}
	a.split.on, a.split.zoomed, a.split.side, a.split.sideMuted = true, false, modeNone, false
	if _, playing := a.playback(a.mode); playing {
		a.splitPin()
		return
	}
	side := a.split.prev
	if !sideable(side) {
		side = modeHongguo
	}
	a.splitSetSide(side)
}

// splitButton is the long-video player bars' 分屏: this player goes beside
// the main pane and plays on there.
func (a *app) splitButton(c *ui.Context) {
	if iconButton(c.Key("split"), iconLayers, 16, white, onOff(a.split.on, "固定到分屏", "分屏")).Clicked() {
		if a.split.on {
			a.splitPin()
		} else {
			a.splitOpen()
		}
	}
}

// splitPin, 固定到分屏, moves the main pane's mode to the side, where it plays
// on, in place of what was there; the main pane goes back to the mode before.
// A mode playing nothing stays in the main pane, where a video can be opened:
// beside, it would only say so (#217).
func (a *app) splitPin() {
	pin := a.mode
	if !a.split.on || !sideable(pin) {
		return
	}
	if _, playing := a.playback(pin); !playing {
		a.toast = modeTitle(pin) + " 现在没有在播：先在这里打开视频，再点「固定到分屏」"
		return
	}
	leftYT := false
	if old := a.split.side; old != modeNone && old != pin {
		a.suspendMode(old)
		leftYT = old == modeYouTube
	}
	a.split.side, a.split.sideMuted = pin, a.muted
	if leftYT {
		a.ytWeb.touch()
	}
	back := a.split.prev
	if back == pin || back == modeNone {
		back = modeDouyin
	}
	a.switchMode(back) // leaves pin alone: it is the side now
}

// splitSetSide puts m beside the main pane, opening it where it was.
func (a *app) splitSetSide(m appMode) {
	if !a.split.on || !sideable(m) || m == a.mode || m == a.split.side {
		return
	}
	leftYT := false
	if old := a.split.side; old != modeNone {
		a.suspendMode(old)
		leftYT = old == modeYouTube
	}
	a.split.side = m
	if leftYT {
		a.ytWeb.touch()
	}
	a.enterMode(m)
	a.setVolume(a.volume, a.muted)
}

// splitSwap brings the side's mode to the main pane and the main's beside
// it (switchMode does both). 抖音 and TikTok stay out of the side, which
// waits for 固定到分屏 then.
func (a *app) splitSwap() {
	if a.split.on && a.split.side != modeNone {
		if !sideable(a.mode) {
			a.toast = a.windowTitle() + " 只能放主栏：在这里选好内容后，点「固定到分屏」放回副栏"
		}
		a.switchMode(a.split.side)
	}
}

// splitClose turns 分屏 off, letting the side's player and its stream go.
func (a *app) splitClose() {
	if !a.split.on {
		return
	}
	side := a.split.side
	if side != modeNone {
		a.suspendMode(side) // while it is the side, so its picture goes from the side pane
	}
	a.split.on, a.split.zoomed, a.split.side = false, false, modeNone
	if side == modeYouTube && a.mode != modeYouTube {
		a.ytWeb.touch()
	}
	a.splitVideo.hide()
	a.splitVideo.player = nil
	a.setVolume(a.volume, a.muted)
	a.redrawerMode(a.mode) // the window's room again
}

// splitSearch, 副栏's 搜索, swaps the side's mode into the main pane, whose
// search box then has the focus.
func (a *app) splitSearch() {
	a.splitSwap()
	a.split.search = true
}

// modeSearchBox is the search box of the mode in the main pane.
func (a *app) modeSearchBox() ui.Handle {
	switch {
	case a.mode == modeHongguo && a.hg != nil:
		return a.hg.searchBox
	case a.mode == modeBili && a.bili != nil:
		return a.bili.searchBox
	case a.mode == modeYouTube && a.yt != nil:
		return a.yt.searchBox
	}
	return a.searchBox
}

// sidePlay is what the side pane shows of its mode's player, read each frame.
type sidePlay struct {
	vp               videoPlayer
	title, err       string
	paused, loading  bool
	at, dur          time.Duration
	toggle           func()
	step             func(d int) // nil where the mode has no other episode or part
	canPrev, canNext bool
	tick             func() // what the mode's own player view does each frame
}

// sidePlayback reads the side mode's player; false while it has none.
func (a *app) sidePlayback() (sidePlay, bool) {
	if !a.split.on {
		return sidePlay{}, false
	}
	return a.playback(a.split.side)
}

// playback reads m's player; false while it has none.
func (a *app) playback(m appMode) (sidePlay, bool) {
	follow := func(vp videoPlayer) {
		if s, ok := vp.(*streamPlayer); ok {
			s.update()
		}
	}
	errText := func(vp videoPlayer, msg string) string {
		if msg != "" {
			return msg
		}
		if vp != nil && vp.Err() != nil {
			return vp.Err().Error()
		}
		return ""
	}
	switch m {
	case modeHongguo:
		if a.hg == nil || a.hg.player == nil {
			break
		}
		hp := a.hg.player
		title := hp.series.Title
		if _, ok := hp.currentEpisode(); ok {
			title += fmt.Sprintf(" · 第%d集", hp.episodeNumber(hp.epIdx))
		}
		return sidePlay{
			vp: hp.pl.vp, title: title, err: errText(hp.pl.vp, hp.errInfo.Message), paused: hp.paused, loading: hp.loading,
			at: hp.at(), dur: hp.duration(), toggle: a.hgTogglePlay,
			step:    func(d int) { a.hgPlayEpisode(hp.epIdx + d) },
			canPrev: hp.epIdx > 0, canNext: hp.epIdx+1 < len(hp.episodes),
			tick: func() { follow(hp.pl.vp); a.hgTick(hp, hp.at(), hp.duration()) },
		}, true
	case modeBili:
		if a.bili == nil {
			break
		}
		if top := a.bili.top(); top != nil && top.kind == biliPageLive && a.bili.live != nil {
			lp := a.bili.live
			return sidePlay{
				vp: lp.pl.vp, title: lp.room.Title, err: errText(lp.pl.vp, lp.errMsg), paused: lp.paused, loading: lp.loading,
				toggle: a.biliToggleLivePlay, tick: func() { follow(lp.pl.vp) },
			}, true
		}
		bp := a.bili.player
		if bp == nil {
			break
		}
		idx, n := bp.partIdx, len(bp.detail.Pages)
		if bp.pgc != nil && len(bp.pgc.Episodes) > 1 {
			idx, n = bp.pgcEpIdx, len(bp.pgc.Episodes)
		}
		return sidePlay{
			vp: bp.pl.vp, title: bp.video.Title, err: errText(bp.pl.vp, bp.errMsg), paused: bp.paused, loading: bp.loading,
			at: bp.at(), dur: bp.duration(), toggle: a.biliTogglePlay, step: a.biliStepPart,
			canPrev: n > 1 && idx > 0, canNext: n > 1 && idx+1 < n,
			tick: func() { follow(bp.pl.vp); a.biliTick(bp, bp.at(), bp.duration()) },
		}, true
	case modeYouTube:
		if a.yt == nil || a.yt.player == nil {
			break
		}
		yp := a.yt.player
		return sidePlay{
			vp: yp.pl.vp, title: yp.video.Title, err: errText(yp.pl.vp, yp.errMsg), paused: yp.paused, loading: yp.loading,
			at: yp.at(), dur: yp.duration(), toggle: a.ytTogglePlay,
			tick: func() { follow(yp.pl.vp); a.ytUpdatePlayback(yp, yp.at(), yp.duration()) },
		}, true
	}
	return sidePlay{}, false
}

// splitView lays the main pane, built by main, beside the side pane, each
// on its own player surface; with the side pane 全屏, the side alone.
func (a *app) splitView(c *ui.Context, main func()) {
	sp, playing := a.sidePlayback()
	if playing && sp.tick != nil {
		sp.tick() // the side's next episode and its retries, though the side pane is not built
	}
	if a.split.zoomed {
		a.sidePane(c, sp, playing)
		return
	}
	if a.split.percent <= 0 {
		a.split.percent = 50
	}
	mainPane := func() { ui.Box(c.Key("split-main")).Fill().Children(main) }
	sidePane := func() { a.sidePane(c, sp, playing) }
	split := ui.SplitPercent
	if a.split.vertical {
		split = ui.SplitVerticalPercent
	}
	split(c, &a.split.percent, mainPane, sidePane).SplitReset(50).
		SplitLimits(ui.SplitLimits{FirstMin: 320, SecondMin: 240}).Label(tl("分屏分隔条")).Fill()
}

// sidePane is the side mode's player: whose it is, its title and buttons
// above, the picture, and play, the episodes and the time below.
func (a *app) sidePane(c *ui.Context, sp sidePlay, playing bool) {
	surface := &a.splitVideo
	surface.begin(a.win)
	defer surface.end()
	surface.off = a.settingsOpen || a.upd.dialogOpen || a.brandMenuOpen || a.hubUI.open || a.picViewer.open || a.loginOpen
	side := a.split.side
	button := func(icon *ui.SVG, label string) bool {
		return iconButton(c, icon, 16, vid.text, label).Tooltip(tl(label)).Clicked()
	}
	// The window's own buttons sit over the pane's top where it reaches the
	// window's top corners: Windows' at the right beside the main pane, and
	// macOS's too once it fills the window. It starts below them there, as
	// narrow as the divider leaves it, so 关闭分屏 stays in reach (#204). The
	// room above drags the window, as a title bar does: with the side pane
	// 全屏 nothing else would.
	top := float32(0)
	if bar := c.TitleBar(); a.split.zoomed && bar.Left+bar.Right > 0 || !a.split.vertical && bar.Right > 0 {
		top = bar.Bottom
	}
	ui.Column(c.Key("split-side")).Fill().Children(func() {
		if top > 0 {
			ui.Box(c.Key("split-side-drag")).Height(top).DragWindow()
		}
		ui.Row(c.Key("split-side-bar")).Height(44).PaddingX(10).Gap(4).AlignItems(ui.Center).Background(ui.RGB(16, 16, 20)).Children(func() {
			if side != modeNone {
				ui.Image(c, modeLogo(side)).Size(20, 20)
				ui.Text(c, tl(modeTitle(side))).FontSize(13).FontWeight(700).TextColor(vid.text).SingleLine().Margin(0, 4)
			}
			ui.Text(c, tl(sp.title)).FontSize(12.5).TextColor(vid.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if side != modeNone {
				if button(iconSearch, "副栏搜索") {
					a.splitSearch()
				}
				if button(onOff(a.split.sideMuted, iconMuted, iconVolume), onOff(a.split.sideMuted, "副栏取消静音", "副栏静音")) {
					a.split.sideMuted = !a.split.sideMuted
					a.setVolume(a.volume, a.muted)
				}
				if button(iconShuffle, "交换主副栏") {
					a.splitSwap()
				}
			}
			if button(onOff(a.split.zoomed, iconShrink, iconExpand), onOff(a.split.zoomed, "退出副栏全屏", "副栏全屏")) {
				a.split.zoomed = !a.split.zoomed
			}
			if !a.split.zoomed && button(iconLayers, onOff(a.split.vertical, "改为左右分屏", "改为上下分屏")) {
				a.split.vertical = !a.split.vertical
			}
			if button(iconClose, "关闭分屏") {
				a.splitClose()
			}
		})
		stage := ui.ButtonBase(c.Key("split-side-stage")).Grow(1).Clip().FocusRing(false).Label(tl("副栏画面"))
		stage.Children(func() {
			surface.background(c, ui.RGB(0, 0, 0))
			switch {
			case playing && sp.vp != nil:
				surface.video(c, sp.vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				if sp.paused && sp.err == "" {
					ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
						ui.Icon(c, iconPlay).Size(48, 48).TextColor(white).Opacity(0.85)
					})
				}
			default:
				a.sideEmpty(c, sp, playing)
			}
			if sp.err != "" {
				ui.Text(c, tl("播放出错："+sp.err)).FontSize(12).TextColor(white).Absolute().Left(12).Right(12).Bottom(12)
			}
		})
		if stage.Clicked() && sp.toggle != nil && sp.vp != nil {
			sp.toggle()
		}
		if !playing {
			return
		}
		ui.Row(c.Key("split-side-controls")).Height(40).PaddingX(10).Gap(4).AlignItems(ui.Center).Background(ui.RGB(16, 16, 20)).Children(func() {
			if button(onOff(sp.paused, iconPlay, iconPause), onOff(sp.paused, "副栏播放", "副栏暂停")) && sp.toggle != nil {
				sp.toggle()
			}
			if sp.step != nil {
				if iconButton(c, iconBack, 16, vid.text, "副栏上一集").Disabled(!sp.canPrev).Clicked() {
					sp.step(-1)
				}
				if iconButton(c, iconNext, 16, vid.text, "副栏下一集").Disabled(!sp.canNext).Clicked() {
					sp.step(1)
				}
			}
			ui.Box(c).Grow(1)
			if sp.dur > 0 {
				ui.Text(c, tl(clock(sp.at)+" / "+clock(sp.dur))).FontSize(12).TextColor(vid.muted).SingleLine()
			}
		})
		if !sp.paused {
			c.After(250 * time.Millisecond) // the time, and the side's tick while the main pane rests
		}
	})
}

// sideEmpty fills the side pane while its mode plays nothing: how to put
// something there, and the other long-video modes to show instead.
func (a *app) sideEmpty(c *ui.Context, sp sidePlay, playing bool) {
	ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(12).Padding(20).Children(func() {
		switch {
		case playing && (sp.loading || sp.vp == nil):
			ui.Text(c, tl("正在打开…")).FontSize(13).TextColor(vid.muted)
			return
		case a.split.side == modeNone:
			ui.Text(c, tl("副栏还没有内容")).FontSize(15).FontWeight(600).TextColor(white)
		default:
			ui.Text(c, tl(modeTitle(a.split.side)+" 现在没有在播")).FontSize(15).FontWeight(600).TextColor(white)
		}
		ui.Text(c, tl("在主栏打开红果、B站、YouTube、人人或影视的视频，点左上角菜单里的「固定到分屏」放到这里")).
			FontSize(12).TextColor(vid.muted).TextAlign(ui.Center)
		ui.Row(c).Gap(8).Wrap().Justify(ui.Center).Children(func() {
			for _, m := range []appMode{modeHongguo, modeBili, modeYouTube} {
				if m == a.mode || m == a.split.side {
					continue
				}
				if ui.Button(c.Key("split-side:"+m.String()), tl("副栏看 "+modeTitle(m))).Clicked() {
					a.splitSetSide(m)
				}
			}
		})
	})
}
