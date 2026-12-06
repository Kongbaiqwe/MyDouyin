package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

func (a *app) hgUIPreferences() hg.FeedPreferences {
	h := a.ensureHG()
	if h.uiPrefs == nil {
		p := a.hgReadFeedPreferences()
		h.uiPrefs = &p
	}
	return *h.uiPrefs
}

func (a *app) hgUIWritePreferences(p hg.FeedPreferences) bool {
	if err := hg.WriteFeedPreferences(a.hgDir(), p); err != nil {
		a.toast = "本地推荐偏好保存失败：" + err.Error()
		return false
	}
	a.ensureHG().uiPrefs = &p
	return true
}

func (a *app) hgUIBlockedSeries(id string) bool {
	return slices.Contains(a.hgUIPreferences().BlockedSeries, id)
}

func (a *app) hgUISetBlockedSeries(id string, blocked bool) {
	p := a.hgUIPreferences()
	p.BlockedSeries = hgUITogglePreference(p.BlockedSeries, id, blocked)
	if a.hgUIWritePreferences(p) {
		a.toast = onOff(blocked, "已在本机标记不想看", "已撤销不想看")
	}
}

func hgUITogglePreference(values []string, value string, on bool) []string {
	values = slices.DeleteFunc(slices.Clone(values), func(s string) bool { return strings.EqualFold(s, value) })
	if on {
		values = append(values, value)
	}
	return values
}

func (a *app) hgPreferenceSettings(c *ui.Context, group func(string, func()), row func(string, string, func())) {
	p := a.hgUIPreferences()
	group("刷剧", func() {
		row("内容范围", "选择刷剧推荐的类型", func() {
			labels := []string{"全部", "真人剧", "漫剧"}
			label := a.hgFeedScope
			if label == "" {
				label = labels[0]
			}
			if trSelect(c.Key("hg-feed-scope"), &label, labels).Width(140).Label(tl("刷剧内容范围")).Changed() {
				if label == labels[0] {
					label = ""
				}
				a.hgSetFeedScope(label)
				a.saveSettings()
			}
		})
	})
	// Old profiles used the strength to turn personalization off. Preserve
	// that state and give the master switch a strength to restore on enable.
	if p.Strength == "off" {
		p.RecommendOff = true
		p.Strength = hg.DefaultFeedPreferences().Strength
	}
	group("本地推荐", func() {
		row("个性推荐", "只在本机计算，不上传", func() {
			on := !p.RecommendOff
			if ui.Switch(c.Key("hg-recommend-on"), &on).Label(tl("个性推荐开关")).Changed() {
				p.RecommendOff = !on
				if a.hgUIWritePreferences(p) && p.RecommendOff {
					a.hgRefreshForYouReasons()
				}
			}
		})
		row("调整力度", "按频率优先放入符合口味的剧，仅调整推荐刷流。", func() {
			values := []string{"light", "medium", "strong"}
			labels := []string{"轻：每 5 部插 1 部", "中：每 3 部插 1 部", "强：每 2 部插 1 部"}
			label := labels[max(0, slices.Index(values, p.Strength))]
			if trSelect(c.Key("hg-strength"), &label, labels).Width(178).Label(tl("调整力度选择")).Changed() {
				if i := slices.Index(labels, label); i >= 0 {
					p.Strength = values[i]
					a.hgUIWritePreferences(p)
				}
			}
		})
		type biasChoice struct{ value, label, note string }
		biases := []biasChoice{
			{"balanced", "均衡", "沿用刷流原顺序，在调整位优先放入符合口味的剧。"},
			{"new", "多推新剧", "按上架日期从近到远排序，同日期时优先新剧列表里的剧。"},
			{"popular", "多推热门", "优先当前热播榜或热门榜里名次靠前的剧。"},
		}
		bias := biases[max(0, slices.IndexFunc(biases, func(b biasChoice) bool { return b.value == p.Bias }))]
		row("推荐偏好", bias.note, func() {
			ui.PopoverMenuButton(c.Key("hg-bias"), tl(bias.label), func(m *ui.Menu) {
				for _, b := range biases {
					if m.Item(tl(b.label)).Radio(b.value == bias.value).Subtitle(tl(b.note)).Chosen() {
						p.Bias = b.value
						a.hgUIWritePreferences(p)
					}
				}
			}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}).Width(126).Label(tl("推荐偏好选择"))
		})
		row("自动连播下一部", "刷流中播完最后可播一集后切到下一部剧。", func() {
			if ui.Switch(c.Key("hg-feed-autoplay"), &p.AutoPlay).Label(tl("自动连播下一部")).Changed() {
				a.hgUIWritePreferences(p)
			}
		})
		signals := a.hgFeedSignals()
		learned := signals.learnedGenres()
		learned = learned[:min(len(learned), 12)]
		genreRow := func(key, title, note string, draft *string, box *ui.Handle, disliked bool) {
			labels := &p.Liked
			if disliked {
				labels = &p.Disliked
			}
			set := func(label string, on bool) bool {
				if on && !disliked && hgUIHasGenre(p.Disliked, label) {
					a.toast = tl(fmt.Sprintf("请先从不想看的类型中移除「%s」", label))
					return false
				}
				next := p
				if disliked {
					next.Disliked = hgUITogglePreference(p.Disliked, label, on)
					if on {
						next.Liked = hgUITogglePreference(p.Liked, label, false)
					}
				} else {
					next.Liked = hgUITogglePreference(p.Liked, label, on)
				}
				if !a.hgUIWritePreferences(next) {
					return false
				}
				p = next
				return true
			}
			row(title, note, func() {
				ui.Row(c.Key(key + "-controls")).Gap(6).AlignItems(ui.Center).Children(func() {
					a.hgPreferenceField(c, key, title, draft, box, func(label string) bool { return set(label, true) })
					var blocked []string
					if !disliked {
						blocked = p.Disliked
					}
					a.hgGenrePicker(c, key, title, *labels, blocked, learned, set)
				})
			})
			a.hgPreferenceChips(c, key, *labels, func(label string) { set(label, false) })
		}
		genreRow("hg-like", "喜欢的类型", "选择类型，也可手动补充红果显示的体裁或标签。", &a.hgLikedDraft, &a.hgLikedBox, false)
		genreRow("hg-dislike", "不想看的类型", "优先于喜欢；偏好只保存到本机，不上传。", &a.hgDislikedDraft, &a.hgDislikedBox, true)
		if n := len(p.BlockedSeries); n > 0 {
			row("不想看的剧", "由排行榜的「不想看」标记，也可在原榜单逐部撤销。", func() {
				if ui.Button(c.Key("hg-unblock-all"), tl("取消全部剧集屏蔽")).Clicked() {
					p.BlockedSeries = nil
					a.hgUIWritePreferences(p)
				}
			})
		}
		summary := "暂无学习记录"
		if len(learned) != 0 {
			summary = fmt.Sprintf("来自 %d 部看过 / 收藏的剧，收藏权重更高", len(signals.weights))
		}
		row("从你的观看学到的", summary, nil)
		if len(learned) != 0 {
			hgUILearningBars(c, learned)
		}
		row("清空学习记录", "不删除显式偏好以及续播、追剧和账号同步记录。", func() {
			if ui.Button(c.Key("hg-clear-learning"), tl(onOff(a.hgClearLearningArmed, "确认清空", "清空…"))).Clicked() {
				if a.hgClearLearningArmed {
					a.hgClearLearningArmed = false
					if err := hg.ClearFeedLearning(a.hgDir()); err != nil {
						a.toast = "清空本地学习记录失败：" + err.Error()
					} else {
						a.hgRefreshForYouReasons()
						a.toast = "已清空本地学习记录"
					}
				} else {
					a.hgClearLearningArmed = true
				}
			}
		})
	})
}

func hgUIHasGenre(labels []string, name string) bool {
	return slices.ContainsFunc(labels, func(label string) bool { return strings.EqualFold(strings.TrimSpace(label), name) })
}

func (a *app) hgGenrePicker(c *ui.Context, key, title string, selected, blocked []string, learned []hg.LearnedGenre, set func(string, bool) bool) {
	b := ui.Button(c.Key(key+"-choose"), tl("选择")).Label(tl("选择") + tl(title))
	open := ui.Local(b, "open", func() bool { return false })
	if b.Clicked() {
		*open = true
	}
	if !*open {
		return
	}

	names := slices.Clone(a.hgUIKnownGenres())
	for _, genre := range learned {
		names = append(names, genre.Name)
	}
	names = append(names, selected...)
	labels := hgFeedLabels(hg.Series{Tags: names})
	winW, winH := c.Size()
	ui.DialogBase(c.Key(key+"-picker"), open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(min(360, winW-48)).MaxHeight(winH-48).Padding(16).Gap(10).Radius(12).Clip().
			Background(pal.popover).Border(1, pal.popoverBd).Label(tl("选择") + tl(title))
		ui.Text(c, tl(title)).FontSize(15).FontWeight(700).TextColor(pal.strong)
		if len(labels) == 0 {
			ui.Text(c, tl("暂无候选类型，可在设置中手动添加。")).FontSize(13).TextColor(pal.muted)
		} else {
			ui.Scroll(c.Key(key+"-choices")).MaxHeight(min(256, winH-184)).Padding(0, barGutter, 0, 0).Gap(2).Children(func() {
				for _, label := range labels {
					checked := hgUIHasGenre(selected, label)
					choice := ui.Checkbox(c.Key(key+"-choice:"+label), &checked, label).MinHeight(30)
					if hgUIHasGenre(blocked, label) && !hgUIHasGenre(selected, label) {
						choice.Disabled(true).Description(tl("已设为不想看"))
					} else if choice.Changed() {
						set(label, checked)
					}
				}
			})
		}
		ui.Row(c).Justify(ui.End).Children(func() {
			if ui.Button(c.Key(key+"-done"), tl("完成")).Clicked() {
				*open = false
			}
		})
	})
}

func hgUILearningBars(c *ui.Context, genres []hg.LearnedGenre) {
	fill := onOff(pal.dark, ui.Hex("#f6493a"), ui.Hex("#c72f24"))
	ui.Column(c.Key("hg-learned-genres")).Padding(0, 16, 10, 16).Gap(2).Children(func() {
		for _, genre := range genres {
			weight := float32(genre.Weight)
			detail := fmt.Sprintf("%s · %d 部剧 · 相对权重 %.0f%%", genre.Name, genre.Count, weight*100)
			ui.Row(c.Key("hg-learned:" + genre.Name)).MinHeight(24).AlignItems(ui.Center).Gap(12).
				Focusable().Label(tl(detail)).Tooltip(tl(detail)).Children(func() {
				ui.Text(c, genre.Name).WidthPercent(38).Shrink(0).SingleLine().FontSize(13).TextColor(pal.text)
				ui.Box(c).Grow(1).Height(8).Radius(4).Clip().Background(pal.well).Children(func() {
					if weight > 0 {
						ui.Box(c).WidthPercent(weight*100).Height(8).Radius(0, 4, 4, 0).Background(fill)
					}
				})
			})
		}
	})
}

func (a *app) hgPreferenceField(c *ui.Context, key, title string, draft *string, box *ui.Handle, add func(string) bool) {
	ui.Row(c.Key(key + "-field")).Gap(6).Width(184).AlignItems(ui.Center).Children(func() {
		in := ui.TextInput(c.Key(key+"-input"), draft).Bind(box).Grow(1).Height(32).Placeholder(tl("输入类型")).Label(tl("输入") + tl(title))
		b := ui.Button(c.Key(key+"-add"), tl("添加"))
		if in.Submitted() || b.Clicked() {
			s := strings.TrimSpace(*draft)
			if s != "" && utf8.RuneCountInString(s) <= 32 && add(s) {
				*draft = ""
			} else if s != "" && utf8.RuneCountInString(s) > 32 {
				a.toast = "类型不能超过 32 个字符"
			}
		}
	})
}

func (a *app) hgPreferenceChips(c *ui.Context, key string, labels []string, remove func(string)) {
	if len(labels) == 0 {
		return
	}
	ui.Row(c.Key(key+"-chips")).Padding(0, 16, 10, 16).Gap(6).Wrap().Children(func() {
		for _, label := range labels {
			if ui.Button(c.Key(key+":"+label), label+" ×").Label(tl("移除 ") + label).Clicked() {
				remove(label)
			}
		}
	})
}

func (a *app) hgRefreshForYouReasons() {
	if f := a.hgActiveFeed(); f != nil {
		clear(f.reasons)
	}
	if a.hg != nil && a.hg.parkedFeed != nil {
		clear(a.hg.parkedFeed.feed.reasons)
	}
}
