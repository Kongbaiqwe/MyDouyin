package app

import (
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
	selectRow := func(key, title, note, current string, labels, values []string, set func(string)) {
		label := labels[0]
		if i := slices.Index(values, current); i >= 0 {
			label = labels[i]
		}
		row(title, note, func() {
			if ui.Select(c.Key(key), &label, labels).Width(126).Label(title).Changed() {
				if i := slices.Index(labels, label); i >= 0 {
					set(values[i])
					a.hgUIWritePreferences(p)
				}
			}
		})
	}
	group("本地推荐", func() {
		selectRow("hg-strength", "调整力度", "仅调整推荐刷流，不影响找剧或原榜单。", p.Strength,
			[]string{"轻", "中", "强", "关闭"}, []string{"light", "medium", "strong", "off"}, func(v string) { p.Strength = v })
		selectRow("hg-bias", "推荐偏好", "只用可确认的元数据；信息不足时不猜测热度或日期。", p.Bias,
			[]string{"均衡", "多推新剧", "多推热门"}, []string{"balanced", "new", "popular"}, func(v string) { p.Bias = v })
		row("自动连播下一部", "刷流中播完最后可播一集后切到下一部剧。", func() {
			if ui.Switch(c.Key("hg-feed-autoplay"), &p.AutoPlay).Label("自动连播下一部").Changed() {
				a.hgUIWritePreferences(p)
			}
		})
		row("喜欢的类型", "填入红果显示的体裁或标签，如漫剧、悬疑。", func() {
			a.hgPreferenceField(c, "hg-like", &a.hgLikedDraft, &a.hgLikedBox, func(label string) bool {
				p.Liked = hgUITogglePreference(p.Liked, label, true)
				p.Disliked = hgUITogglePreference(p.Disliked, label, false)
				return a.hgUIWritePreferences(p)
			})
		})
		a.hgPreferenceChips(c, "hg-like", p.Liked, func(label string) {
			p.Liked = hgUITogglePreference(p.Liked, label, false)
			a.hgUIWritePreferences(p)
		})
		row("不想看的类型", "优先于喜欢；偏好只保存到本机，不上传。", func() {
			a.hgPreferenceField(c, "hg-dislike", &a.hgDislikedDraft, &a.hgDislikedBox, func(label string) bool {
				p.Disliked = hgUITogglePreference(p.Disliked, label, true)
				p.Liked = hgUITogglePreference(p.Liked, label, false)
				return a.hgUIWritePreferences(p)
			})
		})
		a.hgPreferenceChips(c, "hg-dislike", p.Disliked, func(label string) {
			p.Disliked = hgUITogglePreference(p.Disliked, label, false)
			a.hgUIWritePreferences(p)
		})
		if n := len(p.BlockedSeries); n > 0 {
			row("不想看的剧", "由排行榜的「不想看」标记，也可在原榜单逐部撤销。", func() {
				if ui.Button(c.Key("hg-unblock-all"), "取消全部剧集屏蔽").Clicked() {
					p.BlockedSeries = nil
					a.hgUIWritePreferences(p)
				}
			})
		}
		row("清空学习记录", "不删除显式偏好以及续播、追剧和账号同步记录。", func() {
			if ui.Button(c.Key("hg-clear-learning"), onOff(a.hgClearLearningArmed, "确认清空", "清空…")).Clicked() {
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

func (a *app) hgPreferenceField(c *ui.Context, key string, draft *string, box *ui.Handle, add func(string) bool) {
	ui.Row(c.Key(key + "-field")).Gap(6).Width(184).AlignItems(ui.Center).Children(func() {
		in := ui.TextInput(c.Key(key+"-input"), draft).Bind(box).Grow(1).Height(32).Placeholder("输入类型").Label("输入类型")
		b := ui.Button(c.Key(key+"-add"), "添加")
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
			if ui.Button(c.Key(key+":"+label), label+" ×").Label("移除 " + label).Clicked() {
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
