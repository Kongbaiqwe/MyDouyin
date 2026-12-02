package app

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo"
)

// tray.png is logo.png at 32 pixels, the size a tray icon is drawn at.
//
//go:embed tray.png
var trayPNG []byte

// keepInTray decides what closing the main window does: with 关闭窗口时缩到
// 托盘 on it pauses the video and keeps the app (true); off, or once a quit
// is under way, the window closes and the app with it.
func (a *app) keepInTray() bool {
	if !a.closeToTray || a.quitting {
		return false
	}
	a.pausePlayback()
	return true
}

// pausePlayback pauses the player showing, if it plays.
func (a *app) pausePlayback() {
	switch {
	case a.isShortVideo():
		if !a.paused {
			a.toggle()
		}
	case a.hgPlaying():
		if hp := a.hg.player; hp != nil && !hp.paused && !hp.finished {
			a.hgTogglePlay()
		}
	case a.biliPlaying():
		if bp := a.bili.player; bp != nil && !bp.paused && !bp.finished {
			a.biliTogglePlay()
		}
	case a.biliLivePlaying():
		if lp := a.bili.live; lp != nil && !lp.paused {
			a.biliToggleLivePlay()
		}
	case a.ytPlaying():
		if yp := a.yt.player; yp != nil && !yp.paused && !yp.finished {
			a.ytTogglePlay()
		}
	}
}

// hideToTray hides the window, and its Dock icon, behind a tray icon whose
// click brings them back and whose menu quits.
func (a *app) hideToTray() {
	a.setPip(false)
	a.win.Hide()
	mygo.App.Dock.Hide()
	if a.tray != nil {
		return
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{Icon: trayPNG, ToolTip: "MyDouyin"})
	if err != nil {
		log.Printf("douyin: tray: %v", err)
		a.showFromTray() // without a tray nothing could bring the window back
		return
	}
	a.tray = tray
	tray.OnClick(a.showFromTray)
	tray.OnRightClick(func() {
		tray.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Label: "打开 MyDouyin", Click: func(*mygo.MenuItem, *mygo.Window) { a.showFromTray() }},
			mygo.Separator(),
			{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
		}))
		defer tray.SetMenu(nil)
		tray.PopUpMenu()
	})
}

func (a *app) showFromTray() {
	mygo.App.Dock.Show()
	a.win.Show()
	a.win.Restore()
	a.win.Focus()
}
