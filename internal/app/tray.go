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

// pausePlayback pauses the player showing, if it plays, and returns what
// plays it on again; nil when nothing played.
func (a *app) pausePlayback() func() {
	var toggle func()
	switch {
	case a.isShortVideo():
		if !a.paused {
			toggle = a.toggle
		}
	case a.hgPlaying():
		if hp := a.hg.player; hp != nil && !hp.paused && !hp.finished {
			toggle = a.hgTogglePlay
		}
	case a.biliPlaying():
		if bp := a.bili.player; bp != nil && !bp.paused && !bp.finished {
			toggle = a.biliTogglePlay
		}
	case a.biliLivePlaying():
		if lp := a.bili.live; lp != nil && !lp.paused {
			toggle = a.biliToggleLivePlay
		}
	case a.ytPlaying():
		if yp := a.yt.player; yp != nil && !yp.paused && !yp.finished {
			toggle = a.ytTogglePlay
		}
	}
	if toggle != nil {
		toggle()
	}
	return toggle
}

// bossKey is 老板键 (#48): it pauses and hides the window and its Dock or
// taskbar icon at once, behind the tray; pressed again, it brings the
// window back and plays on what it paused.
func (a *app) bossKey() {
	if a.bossHidden {
		resume := a.bossResume
		a.showFromTray()
		mygo.App.Focus() // the app was in the background as the key came
		if resume != nil {
			resume()
		}
		a.redraw()
		return
	}
	// Set before hiding: without a tray hideToTray shows the window again.
	a.bossHidden, a.bossResume = true, a.pausePlayback()
	a.hideToTray()
}

// applyBossKey takes 老板键's key system wide, as bound, in place of the
// one it took before.
func (a *app) applyBossKey() {
	if a.win == nil {
		return
	}
	want := ""
	if ks := a.bound(actBoss).combos; len(ks) > 0 {
		want = ks[0].accelerator()
	}
	if want == a.bossAcc && a.bossErr == "" {
		return
	}
	if a.bossAcc != "" {
		mygo.GlobalShortcut.Unregister(a.bossAcc)
	}
	a.bossAcc, a.bossErr = "", ""
	if want == "" {
		return
	}
	if err := mygo.GlobalShortcut.Register(want, a.bossKey); err != nil {
		log.Printf("douyin: 老板键 %s: %v", want, err)
		a.bossErr = "这个键被别的程序占用了，换一个"
		return
	}
	a.bossAcc = want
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
	a.bossHidden, a.bossResume = false, nil
	mygo.App.Dock.Show()
	a.win.Show()
	a.win.Restore()
	a.win.Focus()
}
