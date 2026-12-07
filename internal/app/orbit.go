package app

import (
	"fmt"
	"strings"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// orbitCardRect is one card's placed rectangle on the orbital canvas.
type orbitCardRect struct {
	x, y, w, h float32
}

var (
	iconRefresh = strokeIcon(`<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>`)
	iconEye     = strokeIcon(`<path d="M2 12s3.5-6.5 10-6.5S22 12 22 12s-3.5 6.5-10 6.5S2 12 2 12z"/><circle cx="12" cy="12" r="2.8"/>`)
	iconEyeOff  = strokeIcon(`<path d="M10.6 5.6A10.4 10.4 0 0 1 12 5.5c6.5 0 10 6.5 10 6.5a17 17 0 0 1-3.3 4.2"/><path d="M6.6 6.6A17.6 17.6 0 0 0 2 12s3.5 6.5 10 6.5c1.5 0 2.9-.3 4.1-.9"/><path d="m3 3 18 18"/>`)
	iconShuffle = strokeIcon(`<path d="m18 14 4 4-4 4"/><path d="m18 2 4 4-4 4"/><path d="M2 18h2a4 4 0 0 0 3.3-1.7l5.4-8.6A4 4 0 0 1 16 6h6"/><path d="M2 6h2a4 4 0 0 1 3.6 2.2"/><path d="M22 18h-6a4 4 0 0 1-3.3-1.8l-.4-.5"/>`)
	iconTrend   = strokeIcon(`<path d="m21 7-7.5 7.5-4.5-4.5L3 16"/><path d="M16 7h5v5"/>`)
	iconSun     = strokeIcon(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/>`)
	iconMoon    = strokeIcon(`<path d="M20.985 12.486a9 9 0 1 1-9.473-9.472c.405-.022.617.46.402.803a6 6 0 0 0 8.268 8.268c.344-.215.825-.004.803.401"/>`)
)

const (
	dockLeft       = float32(16)
	dockCollapsedW = float32(58)
	dockExpandedW  = float32(124)
	dockRowH       = float32(42) // a dock entry, its name beside the icon
	dockStackedH   = float32(52) // a dock entry with its name under the icon (#151)
	// contentLeft is where a page's content starts, right of the dock at rest;
	// the dock, opened, goes over it.
	contentLeft = dockLeft + dockCollapsedW + 14
	// dockAwayLeft is where it starts while the dock is away (pageLeft), and
	// dockEdgeW the strip along the window's left edge that brings it back.
	dockAwayLeft = float32(16)
	dockEdgeW    = float32(10)
)

// dockAway reports whether 播放时隐藏侧栏 has the dock out of the way: a
// video plays, and the page takes the room the dock had (#331).
func (a *app) dockAway() bool { return a.dockAwayWhilePlaying && a.showsPlayer() }

// pageLeft is where a page's content starts: right of the dock at rest, or
// near the window's edge while the dock is away.
func (a *app) pageLeft() float32 { return onOff(a.dockAway(), dockAwayLeft, contentLeft) }

// orbitFrame is the reference size for the Hongguo orbital layout.
const orbitFrameW, orbitFrameH = 1080, 820

func orbitScale(w, h float32) float32 {
	return min(max(min((w-2*contentLeft)/orbitFrameW, h/orbitFrameH), 0.6), 1.3)
}

// chrome is what every page shares, over it: the dock down the left and the
// buttons at the top right (including the update pill when a release is found).
func (a *app) chrome(c *ui.Context, p *page) {
	_, h := a.roomSize(c)
	a.dock(c, h)
	a.topRight(c)
}

func (a *app) pinButton(c *ui.Context) ui.Element {
	pinned := a.alwaysOnTop
	label := onOff(pinned, "取消置顶", "窗口置顶")
	icon := onOff(pinned, iconPinFilled, iconPin)
	color := onOff(pinned, pal.accent, pal.muted)
	b := ui.ButtonBase(c.Key("pin")).Size(32, 32).Center().Radius(999).
		Label(tl(label)).TextColor(color).FocusRing(false)
	bg := ui.Transparent
	if pinned {
		bg = onOff(b.Hovered(), pal.accent.Alpha(0.22), pal.accent.Alpha(0.14))
	} else if b.Hovered() {
		bg = ui.RGBA(128, 128, 128, 0.2)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	b.ContextMenu(func(m *ui.Menu) { // 透明度 at a click, the keys' steps (#15)
		for _, v := range seeThroughSteps {
			if m.Item(seeThroughLabel(v)).Radio(a.seeThrough == v).Chosen() {
				a.pickSeeThrough(v)
			}
		}
	})
	return b.Children(func() { pressedIcon(c, b, icon, 16) }).Tooltip(tl(label + " (" + pinKeyName + ")，右键调透明度"))
}

// accountCardW is the card's width, and accountCardPad its own padding: the
// covers inside it are sized from the two, so that three of them close the
// row exactly.
const (
	accountCardW   = 296
	accountCardPad = 12
)

// accountCard is the card that fades in under the account's picture in the
// top bar, as Douyin's own does: who is signed in, their signature and
// counts, what they keep, and the way out. It fades in as the pointer comes
// over the picture and back out as it leaves the card, with a moment's
// grace to cross the gap between the two.
func (a *app) accountCard(c *ui.Context, anchor ui.Element) {
	// The pointer's place, read from the picture, whose box is always there.
	// The card counts as the picture's own: the pointer crosses into it from
	// the picture, and the gap between the two is bridged by nearby's pad.
	hover := anchor.Hovered()
	if bb := anchor.Bounds(); bb.W > 0 {
		if px, py, _ := anchor.PointerPosition(); a.accountRect.W > 0 {
			hover = hover || nearby(a.accountRect, bb.X+px, bb.Y+py, 8)
		}
	}
	if !hover {
		a.accountMute = false // left it: over the picture again opens it
	}
	hover = hover && !a.accountMute
	if hover {
		a.refreshMe() // its counts as they are now, at most once in accountCooldown
		a.warmLikes()
	}

	// Leaving it is not closing it at once: a pointer on its way somewhere
	// else crosses the gap first, which the fade's own delay covers, and is
	// back before it starts. A press inside closes it straight away.
	fade := ui.Animation{Duration: 180 * time.Millisecond, Ease: func(x float32) float32 { return x * x * (3 - 2*x) }}
	if !hover && !a.accountMute {
		fade.Delay = 200 * time.Millisecond
	}
	target := float32(0)
	if hover {
		target = 1
	}
	card := ui.Column(c.Key("account-card")).Absolute().Top(42).Right(0).Width(accountCardW).Padding(accountCardPad).Gap(9).Radius(14).
		Clip().Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 18, 44, -10, pal.cardShadow).ZIndex(80)
	o := card.AnimateTo("card-fade", target, fade)
	if !hover && o <= 0.01 { // gone: no box left to cross into, no clicks taken
		a.accountRect = ui.Rect{}
		card.Opacity(0).HitTest(func(float32, float32, ui.Rect) bool { return false })
		return
	}
	card.Opacity(o).Translate(0, (1-o)*8)
	if r := card.Bounds(); r.W > 0 {
		a.accountRect = r
	}
	card.Children(func() {
		a.accountCardBody(c)
	})
}

// closeAccountCard shuts the card under the picture, and keeps it shut until
// the pointer has left the picture again: a press inside it goes where it
// says rather than leaving the card over the page it opened.
func (a *app) closeAccountCard() {
	a.accountMute = true
}

// nearby reports whether x, y is within pad of r.
func nearby(r ui.Rect, x, y, pad float32) bool {
	return x >= r.X-pad && x < r.X+r.W+pad && y >= r.Y-pad && y < r.Y+r.H+pad
}

// accountCardBody is the card's content: the account, its 喜欢 in covers,
// the lists it keeps, and 退出登录.
func (a *app) accountCardBody(c *ui.Context) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		a.avatar(c, pal, a.me.Avatar, a.me.Name, 44)
		ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(a.me.Name)).FontSize(15.5).FontWeight(700).TextColor(pal.strong).SingleLine()
			ui.Row(c).Gap(12).AlignItems(ui.Baseline).Children(func() {
				a.accountCounts(c, a.me, true, 11, 12)
			})
		})
	})
	if sig := strings.Join(strings.Fields(a.me.Signature), " "); sig != "" {
		ui.Text(c, tl(sig)).FontSize(11.5).TextColor(pal.faint).MaxLines(2)
	}
	var ids []string
	if h := a.me.Handle; h != "" {
		ids = append(ids, onOff(a.isTikTok(), "@"+h, "抖音号 "+h))
	}
	if a.me.Place != "" {
		ids = append(ids, "IP属地 "+a.me.Place)
	}
	if len(ids) > 0 {
		ui.Text(c, tl(strings.Join(ids, "   "))).FontSize(10.5).TextColor(pal.faint).SingleLine()
	}

	// 我的喜欢, in its first covers, as Douyin's card has it.
	if p := a.mine["喜欢"]; p != nil {
		a.accountLikeBlock(c, p)
	}
	a.accountRow(c, "收藏", "我的收藏", iconStar, count(a.me.Saves))
	a.accountRow(c, "观看历史", "观看历史", iconHistory, "30天内")
	a.accountRow(c, "稍后再看", "稍后再看", iconLater, "")
	a.accountRow(c, "作品", "我的作品", iconGrid, count(a.me.Works))
	a.accountSwitcher(c)

	ui.Box(c).Height(1).Background(pal.hairline).Margin(2, 0, 2, 0)
	lb := ui.ButtonBase(c.Key("acc:out")).Row().Height(32).PaddingX(8).Gap(8).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl("退出登录")).Cursor(ui.CursorPointer)
	if lb.Hovered() {
		lb.Background(pal.hover)
	}
	lb.Children(func() {
		ui.Icon(c, iconLogout).Size(15, 15).TextColor(pal.faint)
		ui.Text(c, tl("退出登录")).FontSize(13).TextColor(pal.muted).Grow(1)
	})
	if lb.Clicked() {
		a.closeAccountCard()
		a.logout()
	}
}

// relationTab is a list of the 关注 / 粉丝 dialog, in its order.
type relationTab int

const (
	relFollowing relationTab = iota
	relFollowers
)

var relationNames = [...]string{relFollowing: "关注", relFollowers: "粉丝"}

// relationList is one tab's accounts, a page at a time as it scrolls to its end.
type relationList struct {
	next          dy.Pager[dy.User]
	users         []dy.User
	loading, done bool
	err           string
	list          ui.ListState
}

// relationDialog lists the accounts the signed-in one follows and those
// following it, as the web's does from the counts, on the platform it was
// opened for.
type relationDialog struct {
	open   bool
	tiktok bool
	tab    relationTab
	lists  [len(relationNames)]*relationList
}

// openRelations opens the 关注 / 粉丝 dialog at tab, over the account card,
// which it closes.
func (a *app) openRelations(tab relationTab) {
	var following, followers dy.Pager[dy.User]
	switch {
	case a.isTikTok() && a.tt != nil:
		following, followers = a.tt.Following(), a.tt.Followers()
	case !a.isTikTok() && a.c != nil && a.me.ID != "":
		following, followers = a.c.Following(a.me.ID), a.c.Followers(a.me.ID)
	default:
		return
	}
	a.closeAccountCard()
	a.relations = relationDialog{open: true, tiktok: a.isTikTok(), tab: tab,
		lists: [...]*relationList{relFollowing: {next: following}, relFollowers: {next: followers}}}
}

// moreRelations loads l's next page, unless one is on its way or there is none.
func (a *app) moreRelations(l *relationList) {
	if l.loading || l.done {
		return
	}
	l.loading, l.err = true, ""
	next := l.next
	go func() {
		us, err := next()
		a.post(func() {
			l.loading = false
			switch {
			case err != nil:
				l.err = "没载入：" + err.Error()
			case len(us) == 0:
				l.done = true
			default:
				l.users = append(l.users, us...)
			}
		})
	}()
}

// relationsDialog is the 关注 / 粉丝 dialog: a tab for each list, each
// account in it a press away from its videos, with its follow button.
func (a *app) relationsDialog(c *ui.Context) {
	d := &a.relations
	if !d.open {
		return
	}
	if a.isTikTok() != d.tiktok { // its lists are the other platform's
		d.open = false
		return
	}
	ui.DialogBase(c.Key("relations"), &d.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(400).Height(560).Padding(14, 0, 0, 0).Gap(4).Radius(14).Background(pal.raised).Label(tl("关注和粉丝"))
		ui.Row(c).Height(40).PaddingX(22).Gap(26).AlignItems(ui.Center).Children(func() {
			for tab, name := range relationNames {
				tab := relationTab(tab)
				on := tab == d.tab
				b := ui.ButtonBase(c.Key("rel-tab:" + name)).Column().Gap(5).AlignItems(ui.Center).FocusRing(false).Label(tl(name + "列表"))
				b.Children(func() {
					color := onOff(on || b.Hovered(), pal.strong, pal.muted)
					ui.Text(c, tl(name)).FontSize(15).FontWeight(onOff(on, 700, 500)).TextColor(color).SingleLine()
					bar := ui.Box(c).Width(16).Height(3).Radius(2)
					if on {
						bar.Background(pal.accent)
					}
				})
				if b.Clicked() {
					d.tab = tab
				}
			}
			ui.Box(c).Grow(1)
			if iconButton(c.Key("close"), iconClose, 16, pal.muted, "关闭关注和粉丝").Clicked() {
				d.open = false
			}
		})
		l := d.lists[d.tab]
		ui.List(c.Key("rel-list:"+relationNames[d.tab]), &l.list, len(l.users)+1, func(i int) {
			if i == len(l.users) {
				a.relationsFoot(c, l)
				return
			}
			u := l.users[i]
			fallback := u.FollowStatus
			if d.tab == relFollowing {
				fallback = max(fallback, 1) // followed, whatever the list says
			}
			ui.Row(c.Key("rel:"+u.ID)).Padding(6, 18, 6, 14).Gap(10).AlignItems(ui.Center).Children(func() {
				b := ui.ButtonBase(c.Key("open")).Row().Gap(12).Padding(6, 8).Radius(10).Grow(1).Shrink(1).MinWidth(0).
					AlignItems(ui.Center).FocusRing(false).Label(tl(u.Name)).Cursor(ui.CursorPointer)
				if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() {
					a.avatar(c, pal, u.Avatar, u.Name, 40)
					ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Text(c, tl(u.Name)).FontSize(14).FontWeight(600).TextColor(pal.text).SingleLine()
						if sig := strings.Join(strings.Fields(u.Signature), " "); sig != "" {
							ui.Text(c, tl(sig)).FontSize(12).TextColor(pal.faint).SingleLine()
						}
					})
				})
				if b.Clicked() {
					d.open = false
					a.openAuthorHandle(a.cur(), u.Name, u.ID, u.Handle)
				}
				a.followPill(c, u.ID, u.UID, u.Name, fallback)
			})
		}).Grow(1)
	})
}

// relationsFoot ends a list of the 关注 / 粉丝 dialog: loading, why it did
// not load, or that there is no one. The list builds it only as it scrolls
// into view, which is when the next page loads; the pager knows without
// asking that there is none after the last.
func (a *app) relationsFoot(c *ui.Context, l *relationList) {
	if l.err == "" {
		a.moreRelations(l)
	}
	ui.Row(c.Key("foot")).Padding(12, 16, 16, 16).Justify(ui.Center).Children(func() {
		switch {
		case l.loading:
			ui.Text(c, tl("载入中…")).FontSize(12).TextColor(pal.faint)
		case l.err != "":
			ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl(l.err)).FontSize(12).TextColor(pal.faint)
				if ui.Button(c.Key("retry"), tl("重试")).Clicked() {
					a.moreRelations(l)
				}
			})
		case l.done && len(l.users) == 0:
			ui.Text(c, tl("还没有人")).FontSize(12).TextColor(pal.faint)
		}
	})
}

// warmLikes asks for 我的喜欢's first page as the account card opens, so its
// three covers are there before 主页-喜欢 has been entered. It asks only for a
// page that has nothing yet, nothing in flight and no error: a failed fetch
// would otherwise be retried every frame the card is open.
func (a *app) warmLikes() {
	p := a.mine["喜欢"]
	if p == nil || p.next == nil || len(p.list) > 0 || p.fetching || p.done || p.msg != "" {
		return
	}
	a.more(p)
}

// accountLikeBlock is 我的喜欢 in the card: its first covers, a press away
// from the list itself. The covers come from the page's first fetch, which
// accountCard asks for as the card opens (warmLikes), not only once 主页-喜欢
// has been entered.
func (a *app) accountLikeBlock(c *ui.Context, p *page) {
	b := ui.ButtonBase(c.Key("acc:喜欢")).Column().Gap(8).Padding(8).Radius(10).
		AlignItems(ui.Stretch).FocusRing(false).Label(tl("我的喜欢")).Cursor(ui.CursorPointer)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconHeartFill).Size(15, 15).TextColor(pal.accent)
			ui.Text(c, tl("我的喜欢")).FontSize(13).FontWeight(600).TextColor(pal.text).Grow(1)
			ui.Icon(c, iconNext).Size(13, 13).TextColor(pal.faint)
		})
		if len(p.list) == 0 {
			return
		}
		ui.Row(c).Gap(6).Children(func() {
			// Widths by hand, so that the three of them close the row
			// exactly however the gaps are counted.
			w := float32(accountCardW-2*accountCardPad-2*8-2*6) / 3
			for i := 0; i < 3 && i < len(p.list); i++ {
				v := p.list[i].v
				cov := ui.Box(c).Width(w).AspectRatio(3.0 / 4).Radius(6).Clip().Background(pal.well)
				cov.Children(func() {
					if bmp := a.img.getSized(v.Cover, coverEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
					}
				})
			}
		})
	})
	if b.Clicked() {
		a.closeAccountCard()
		a.showMine("喜欢")
	}
}

// accountRow is one of the card's lists: its mark, its name and its count,
// a press away from the list itself. A list the platform does not keep has
// no row.
func (a *app) accountRow(c *ui.Context, tab, label string, icon *ui.SVG, value string) {
	if a.mine[tab] == nil {
		return
	}
	if a.isTikTok() { // its account says nothing of its saves or works
		value = ""
	}
	b := ui.ButtonBase(c.Key("acc:" + tab)).Row().Height(32).PaddingX(8).Gap(9).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl(label)).Cursor(ui.CursorPointer)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(15, 15).TextColor(pal.muted)
		ui.Text(c, tl(label)).FontSize(13).TextColor(pal.text).Grow(1)
		if value != "" {
			ui.Text(c, tl(value)).FontSize(12).TextColor(pal.faint)
		}
		ui.Icon(c, iconNext).Size(13, 13).TextColor(pal.faint)
	})
	if b.Clicked() {
		a.closeAccountCard()
		a.showMine(tab)
	}
}

// windowTopControls renders the window-scoped controls (update pill, theme,
// always-on-top, settings). In a horizontal split they stay at the window's
// true top-right (inside the side pane's top bar, next to the OS caption
// buttons) instead of crowding the main pane.
func (a *app) windowTopControls(c *ui.Context, compact bool) {
	if !compact {
		a.updatePill(c)
	}
	themeIcon := onOff(pal.dark, iconSun, iconMoon)
	themeLabel := onOff(pal.dark, "切换浅色主题", "切换深色主题")
	if iconButton(c.Key("theme"), themeIcon, 16, pal.muted, themeLabel).Clicked() {
		a.toggleTheme()
	}
	if a.pinButton(c).Clicked() {
		a.toggleAlwaysOnTop()
	}
	ui.Box(c.Key("settings-wrap")).Children(func() {
		if iconButton(c.Key("settings"), iconSettings, 16, onOff(a.settingsOpen, pal.strong, pal.muted), "设置").Clicked() {
			a.settingsOpen = true
		}
		if a.upd.found != nil && (a.upd.dismissed || compact) && !a.upd.busy {
			ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).Background(pal.accent).
				HitTest(func(float32, float32, ui.Rect) bool { return false })
		}
	})
}

func (a *app) topRight(c *ui.Context) {
	horizSplit := a.splitHorizontal()
	right := float32(18)
	if !horizSplit {
		right += windowTitleBarRight(c)
	} else {
		right = 14
	}
	row := ui.Row(c.Key("top-right")).Absolute().Top(11).Right(right).Gap(6).AlignItems(ui.Center).ZIndex(30)
	w, _ := a.roomSize(c)
	if b := row.Bounds(); b.W > 0 {
		measured(c, &a.topRightX, b.X)
	} else {
		measured(c, &a.topRightX, w-right)
	}
	nameW := onOff(w < 1100, float32(56), 100) // the search field's, in a narrow window
	row.Children(func() {
		if !horizSplit {
			a.updatePill(c)
			themeIcon := onOff(pal.dark, iconSun, iconMoon)
			themeLabel := onOff(pal.dark, "切换浅色主题", "切换深色主题")
			if iconButton(c.Key("theme"), themeIcon, 16, pal.muted, themeLabel).Clicked() {
				a.toggleTheme()
			}
			if a.pinButton(c).Clicked() {
				a.toggleAlwaysOnTop()
			}
		}
		if a.mode == modeHongguo && a.hg != nil && a.hg.showsGrid() {
			// Smaller cards, about twice the dramas to a screen (#199).
			if iconButton(c.Key("hg-dense"), iconGridDense, 16, onOff(a.hgDenseGrid, pal.strong, pal.muted), onOff(a.hgDenseGrid, "标准排列", "紧凑排列")).Clicked() {
				a.hgDenseGrid = !a.hgDenseGrid
			}
		}
		if a.isShortVideo() {
			if !a.isTikTok() {
				if iconButton(c.Key("dm"), iconChat, 16, onOff(a.dms != nil, pal.strong, pal.muted), onOff(a.dms != nil, "收起私信", "私信")).Clicked() {
					if a.dms != nil {
						a.dms = nil
					} else {
						a.openDMs()
					}
				}
				ui.Box(c.Key("bell-wrap")).Children(func() {
					if iconButton(c.Key("bell"), iconBell, 16, onOff(a.notes != nil, pal.strong, pal.muted), onOff(a.notes != nil, "收起通知", "通知")).Clicked() {
						if a.notes != nil {
							a.notes = nil
						} else {
							a.openNotes()
						}
					}
					if a.unread > 0 {
						ui.Box(c).Absolute().Top(3).Right(2).MinWidth(15).Height(15).PaddingX(4).Radius(8).
							Background(pal.accent).Center().
							HitTest(func(float32, float32, ui.Rect) bool { return false }). // the bell under it takes the click
							Children(func() {
								ui.Text(c, tl(fmt.Sprint(min(a.unread, 99)))).FontSize(9.5).FontWeight(700).TextColor(white)
							})
					}
				})
			}
			switch {
			case a.signedIn || a.me.Name != "":
				mine := a.mine[a.mineTab]
				on := a.isMine(a.pages[0])
				b := ui.ButtonBase(c.Key("account")).Height(32).Padding(0, 11, 0, 5).Gap(7).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl(onOff(mine != nil, "我的", a.me.Name))) // 我的 once it can open
				b.Background(onOff(on || b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, onOff(on, pal.tabActiveBd, pal.pillBorder)).Children(func() {
					a.avatar(c, pal, a.me.Avatar, a.me.Name, 22)
					ui.Text(c, tl(a.me.Name)).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
				})
				if b.Clicked() && mine != nil {
					a.closeAccountCard()
					a.showMine(a.mineTab)
				}
				// Until 我的 is known the card would have nothing to open.
				if a.mine != nil {
					a.accountCard(c, b)
				}
			case a.c != nil || a.isTikTok():
				b := ui.ButtonBase(c.Key("login")).Height(32).PaddingX(12).Gap(6).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
				b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
					ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
					ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
				})
				if b.Clicked() {
					a.openActiveLogin()
				}
			}
		} else if a.mode == modeHongguo && a.hg != nil {
			a.hgAccountCapsule(c, nameW)
		} else if a.mode == modeBili && a.bili != nil {
			b := a.bili
			if b.signedIn {
				btn := ui.ButtonBase(c.Key("bili-account")).Height(32).Padding(0, 11, 0, 5).Gap(7).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl(biliFirstNonEmpty(b.account.Name, "B站账号")))
				on := b.accountOpen
				btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
					Border(1, onOff(on || b.account.IsVIP(), pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
					a.biliAvatar(c, b, b.account.Avatar, b.account.Name, 22)
					ui.Text(c, tl(biliFirstNonEmpty(b.account.Name, "已登录"))).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
				})
				if btn.Clicked() {
					b.accountOpen = !b.accountOpen
				}
			} else if b.svc != nil {
				btn := ui.ButtonBase(c.Key("bili-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
				btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
					ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
					ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
				})
				if btn.Clicked() {
					a.biliOpenLogin()
				}
			}
		} else if a.mode == modeYouTube && a.yt != nil {
			y := a.yt
			if y.signedIn {
				btn := ui.ButtonBase(c.Key("yt-account")).Height(32).Padding(0, 11, 0, 5).Gap(7).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl(ytFirstNonEmpty(y.account.Name, "YouTube 账号")))
				on := y.accountOpen
				btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
					Border(1, onOff(on, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
					a.ytAvatar(c, y, y.account.Avatar, y.account.Name, 22)
					ui.Text(c, tl(ytFirstNonEmpty(y.account.Name, "已登录"))).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
				})
				if btn.Clicked() {
					y.accountOpen = !y.accountOpen
				}
			} else if y.svc != nil {
				btn := ui.ButtonBase(c.Key("yt-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
				btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
					ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
					ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
				})
				if btn.Clicked() {
					a.ytOpenLogin()
				}
			}
		} else if a.mode == modeFanqie && a.fq != nil {
			a.fqTopRight(c)
		}
		if !horizSplit {
			ui.Box(c.Key("settings-wrap")).Children(func() {
				if iconButton(c.Key("settings"), iconSettings, 16, onOff(a.settingsOpen, pal.strong, pal.muted), "设置").Clicked() {
					a.settingsOpen = true
				}
				if a.upd.found != nil && a.upd.dismissed && !a.upd.busy {
					ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).Background(pal.accent).
						HitTest(func(float32, float32, ui.Rect) bool { return false })
				}
			})
		}
	})
}

// dockLook is how a dock's entries show their names: beside the icons as the
// pointer opens the dock, or always under them (设置 › 侧栏显示文字, #151),
// the dock then as narrow as at rest.
type dockLook struct {
	stacked    bool
	labelAlpha float32
}

// dockFrame starts a mode's left dock of rows entries and divs dividers,
// centred down a window winH high, and tells its entries how to look.
func (a *app) dockFrame(c *ui.Context, key string, winH float32, rows, divs int) (ui.Element, dockLook) {
	look := dockLook{stacked: a.dockLabels}
	estH := 16 + float32(rows)*(onOff(look.stacked, dockStackedH, dockRowH)+5) + float32(divs)*9
	dock := ui.Column(c.Key(key)).Absolute().Left(dockLeft).Top(max(66, (winH-estH)/2)).
		Padding(8, 7).Gap(5).Radius(22).Clip().AlignItems(ui.Stretch).
		Background(pal.dockTint).Border(1, pal.dockBorder).
		InsetShadow(0, 1, 0, 0, pal.dockInset).Shadow(0, 16, 38, -8, pal.dockShadow).ZIndex(35)
	if a.dockAway() {
		// Away, it waits past the window's left edge: the pointer at that edge
		// brings it out over the page, until it leaves the dock.
		edge := ui.Box(c.Key(key + "-edge")).Absolute().Left(0).Top(topBarHeight).Bottom(0).ZIndex(34)
		out := edge.Hovered() || dock.Hovered()
		edge.Width(onOff(out, dockLeft+dockExpandedW, dockEdgeW))
		shown := dock.AnimateTo("away", onOff(out, float32(1), 0), ui.Snappy)
		dock.Translate(-(dockLeft+dockExpandedW+40)*(1-shown), 0)
	}
	if look.stacked {
		return dock.Width(dockCollapsedW), look
	}
	progress := min(max(dock.AnimateTo("expand", onOff(dock.Hovered(), float32(1), 0), ui.Snappy), 0), 1)
	look.labelAlpha = min(max((progress-0.2)/0.8, 0), 1)
	open := onOff(uiEnglish.Load(), dockExpandedW+36, dockExpandedW) // room for New releases, Watch history
	return dock.Width(dockCollapsedW + (open-dockCollapsedW)*progress), look
}

// dockRow draws one entry of a mode's left dock and reports whether it was
// clicked. A dot, when named, marks something new behind the entry.
func dockRow(c *ui.Context, key string, icon *ui.SVG, label string, on bool, activeText ui.Color, look dockLook, dot string) bool {
	b := ui.ButtonBase(c.Key(key)).Radius(14).AlignItems(ui.Center).FocusRing(false).Label(tl(label))
	if look.stacked {
		b.Column().Height(dockStackedH).Gap(3).Justify(ui.Center)
	} else {
		b.Row().Height(dockRowH).PaddingX(11).Gap(10).Justify(ui.Start)
	}
	bg, color := ui.Transparent, pal.muted
	switch {
	case on:
		bg, color = pal.dockActiveBg, activeText
	case b.Hovered():
		bg, color = pal.dockHoverBg, pal.text
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 140 * time.Millisecond, Oklab: true}))
	iconScale := float32(1)
	switch {
	case b.Pressed():
		iconScale = 0.9
	case b.Hovered():
		iconScale = 1.1
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(22, 22).TextColor(color).AnimatePose(ui.Pose{Scale: iconScale}, ui.Snappy)
		if dot != "" {
			ui.Box(c.Key(key+"-dot")).Absolute().Top(onOff(look.stacked, float32(6), 8)).Left(27).Size(8, 8).Radius(4).
				Background(pal.accent).Label(tl(dot))
		}
		switch {
		case look.stacked && uiEnglish.Load(): // two short lines under the icon, the dock no wider
			size := float32(9.5)
			for _, w := range strings.Fields(tl(label)) { // a long word smaller, not broken: Downloads
				size = min(size, onOff(len(w) > 10, float32(7.5), onOff(len(w) > 8, float32(8.5), size)))
			}
			ui.Text(c, tl(label)).FontSize(size).LineHeight(1.05).FontWeight(onOff(on, 600, 500)).TextColor(color).
				MaxLines(2).TextAlign(ui.Center).MaxWidth(dockCollapsedW - 12)
		case look.stacked:
			ui.Text(c, tl(label)).FontSize(11).FontWeight(onOff(on, 600, 500)).TextColor(color).SingleLine()
		case look.labelAlpha > 0.01:
			ui.Text(c, tl(label)).FontSize(13.5).FontWeight(onOff(on, 600, 500)).
				TextColor(color).SingleLine().Opacity(look.labelAlpha).
				AnimatePose(ui.Pose{X: (1 - look.labelAlpha) * -6}, ui.Snappy)
		}
	})
	return b.Clicked()
}

// dock is the navigation down the left of every page: icons at rest, their
// names as the pointer comes over it, or always under them (#151). The root
// shown is marked; pressing it again refreshes its feed.
func (a *app) dock(c *ui.Context, h float32) {
	type dockItem struct {
		key   string
		icon  *ui.SVG
		label string
		page  *page
		div   bool
	}
	var items []dockItem
	if a.isTikTok() {
		if a.ttFeed != nil {
			items = append(items, dockItem{key: "tt-feed", icon: iconSpark, label: "For You", page: a.ttFeed})
		}
		if a.ttFollow != nil {
			items = append(items, dockItem{key: "tt-follow", icon: iconFollow, label: "关注", page: a.ttFollow})
		}
		if a.ttLive != nil {
			items = append(items, dockItem{key: "tt-live", icon: iconLive, label: "直播", page: a.ttLive})
		}
	} else {
		if a.picks != nil {
			items = append(items, dockItem{key: "picks", icon: iconCompass, label: "精选", page: a.picks})
		}
		if a.feed != nil {
			items = append(items, dockItem{key: "feed", icon: iconSpark, label: "推荐", page: a.feed})
		}
		if a.follow != nil || a.friends != nil {
			items = append(items, dockItem{key: "div0", div: true})
		}
		if a.follow != nil {
			items = append(items, dockItem{key: "follow", icon: iconFollow, label: "关注", page: a.follow})
		}
		if a.friends != nil {
			items = append(items, dockItem{key: "friends", icon: iconFriends, label: "朋友", page: a.friends})
		}
		if a.live != nil || a.drama != nil {
			items = append(items, dockItem{key: "div1", div: true})
		}
		if a.live != nil {
			items = append(items, dockItem{key: "live", icon: iconLive, label: "直播", page: a.live})
		}
		if a.drama != nil {
			items = append(items, dockItem{key: "drama", icon: iconDrama, label: "短剧", page: a.drama})
		}
		if a.lv.page != nil { // the videos of folders here (#273)
			items = append(items, dockItem{key: "div2", div: true}, dockItem{key: "local", icon: iconFolder, label: "本地", page: a.lv.page})
		}
	}

	rows, divs := 1, 1 // 历史 and the divider
	for _, it := range items {
		if it.div {
			divs++
		} else {
			rows++
		}
	}
	root := a.pages[0]
	dock, look := a.dockFrame(c, "dock", h, rows, divs)
	dock.Children(func() {
		if dockRow(c, "dock:hist", iconHistory, "历史", a.hubUI.open, pal.strong, look, "") {
			a.openHubHistory()
		}
		ui.Box(c.Key("div-hist")).Height(1).Margin(2, 10).Background(pal.hairline)
		for _, it := range items {
			if it.div {
				ui.Box(c.Key(it.key)).Height(1).Margin(2, 10).Background(pal.hairline)
				continue
			}
			if dockRow(c, "dock:"+it.key, it.icon, it.label, it.page == root, pal.strong, look, "") && it.page != nil {
				a.root(it.page)
			}
		}
	})
}

// orbitCardMotion brings a ring's covers in one after another, clockwise, as
// the ring before fades: a card is a video's, so 换一批 replaces them.
func orbitCardMotion(i int) ui.ElementTransition {
	return ui.ElementTransition{
		Position:     true,
		Animation:    &ui.Animation{Spring: ui.Smooth.Spring, Delay: time.Duration(i) * 20 * time.Millisecond},
		Enter:        &ui.Motion{Opacity: 0, Scale: 0.94, Y: 10},
		Exit:         &ui.Motion{Opacity: 0, Scale: 0.97},
		ExitDuration: 160 * time.Millisecond,
	}
}

// coverFade fades a cover in once loaded, rather than popping over its card.
var coverFade = ui.ElementTransition{Duration: 120 * time.Millisecond, Enter: &ui.Motion{Opacity: 0}}
