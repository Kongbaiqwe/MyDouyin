package app

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/testutil"
)

func BenchmarkHGPreferenceSettings(b *testing.B) {
	dir := testutil.PersistentTempDir(b)
	a := withRoots(&app{
		pages:        []*page{stub("推荐", 1)},
		settingsFile: filepath.Join(dir, "settings.json"),
		hgDirect:     true,
		newHGService: func(hg.Config) (hg.Service, error) { return &stubHGService{}, nil },
	})
	h := a.ensureHG()
	if err := hg.WriteFeedPreferences(a.hgDir(), hg.DefaultFeedPreferences()); err != nil {
		b.Fatal(err)
	}
	if err := hg.ClearFeedLearning(a.hgDir()); err != nil {
		b.Fatal(err)
	}
	for i := range 64 {
		id := fmt.Sprintf("series-%d", i)
		s := hg.Series{ID: id, Category: "奇幻", Tags: []string{"都市", "武侠"}}
		if err := h.hist.RecordProgress(s, hg.Episode{ID: id + "-1"}, time.Second); err != nil {
			b.Fatal(err)
		}
		if i < hgDetailCacheMax {
			h.detailCache[id] = &hgDetailCacheEntry{series: s, savedAt: time.Now()}
		}
	}
	a.openSettings(settingsChannels)
	tt := newTester(a)
	tt.Frame()
	tt.Scroll(650, 475, 0, 780)
	if !tt.HasText("来自 64 部看过 / 收藏的剧") {
		b.Fatalf("missing fixture learning summary in %q", tt.Texts())
	}
	b.ReportAllocs()
	for b.Loop() {
		tt.Frame()
	}
}

func TestHGPreferenceSettingsSwitchAndChoices(t *testing.T) {
	a, tt := newHGTestAppInDir(testutil.PersistentTempDir(t), &stubHGService{})
	prefs := hg.DefaultFeedPreferences()
	prefs.Strength = "off"
	if err := hg.WriteFeedPreferences(a.hgDir(), prefs); err != nil {
		t.Fatal(err)
	}
	a.openSettings(settingsChannels)
	tt.Frame()
	tt.Scroll(650, 475, 0, 210)

	if !tt.HasText("只在本机计算，不上传") {
		t.Fatal("missing local recommendation switch note")
	}
	clickHGPreferenceSetting(t, tt, "个性推荐开关")
	got := readHGPreferenceTest(t, a)
	if got.RecommendOff || got.Strength != "light" {
		t.Fatalf("enabling legacy profile saved %+v", got)
	}
	clickHGPreferenceSetting(t, tt, "调整力度选择")
	for _, label := range []string{"轻：每 5 部插 1 部", "中：每 3 部插 1 部", "强：每 2 部插 1 部"} {
		if !tt.HasText(label) {
			t.Fatalf("missing strength choice %q", label)
		}
	}
	const strong = "强：每 2 部插 1 部"
	const bias = "推荐偏好选择"
	t.Logf("before selecting 强: %s", hgPreferenceGeometry(tt, bias, strong))
	err := tt.Click(strong)
	t.Logf("after selecting 强: %s", hgPreferenceGeometry(tt, bias, strong))
	if err != nil {
		t.Fatal(err)
	}
	clickHGPreferenceSetting(t, tt, bias)
	for _, note := range []string{"沿用刷流原顺序", "按上架日期从近到远排序", "优先当前热播榜或热门榜"} {
		if !tt.HasText(note) {
			t.Fatalf("missing bias explanation %q in %q", note, tt.Texts())
		}
	}
	clickHGPreference(t, tt, "多推新剧")
	clickHGPreferenceSetting(t, tt, "个性推荐开关")
	got = readHGPreferenceTest(t, a)
	if !got.RecommendOff || got.Strength != "strong" || got.Bias != "new" || !got.AutoPlay {
		t.Fatalf("disabling saved %+v", got)
	}
	clickHGPreferenceSetting(t, tt, "个性推荐开关")
	got = readHGPreferenceTest(t, a)
	if got.RecommendOff || got.Strength != "strong" || got.Bias != "new" {
		t.Fatalf("re-enabling saved %+v", got)
	}
}

func clickHGPreferenceSetting(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	visible := func() bool {
		r, found := tt.Find(label)
		return found && r.W > 0 && r.H > 0 && r.X >= 0 && r.Y >= 0 && r.X+r.W <= 1100 && r.Y+r.H <= 760
	}
	if !visible() {
		tt.Scroll(650, 475, 0, -10000)
		for range 20 {
			if visible() {
				break
			}
			tt.Scroll(650, 475, 0, 96)
		}
	}
	if !visible() {
		t.Fatalf("%q is not clickable after scrolling: %s", label, hgPreferenceGeometry(tt, label, "强：每 2 部插 1 部"))
	}
	if err := tt.Click(label); err != nil {
		t.Fatalf("%v; %s", err, hgPreferenceGeometry(tt, label, "强：每 2 部插 1 部"))
	}
}

func hgPreferenceGeometry(tt *ui.Tester, label, choice string) string {
	visible, found := tt.Find(label)
	choiceRect, choiceFound := tt.Find(choice)
	strength, _ := tt.Access("调整力度选择")
	engine := reflect.ValueOf(tt).Elem().FieldByName("rt").Elem()
	labels, states := engine.FieldByName("labels"), engine.FieldByName("states")
	details := fmt.Sprintf("%q visible=%+v found=%v focusID=%d strengthFocused=%v targetFocused=%v strengthExpanded=%v choiceFound=%v choiceVisible=%+v nativeMenu=%v",
		label, visible, found, engine.FieldByName("focused").Uint(), tt.Focused("调整力度选择"), tt.Focused(label),
		strength.Expanded, choiceFound, choiceRect, tt.Menu())
	for idx := range labels.Len() {
		entry := labels.Index(idx)
		if entry.FieldByName("text").String() != label {
			continue
		}
		state := states.MapIndex(entry.FieldByName("id")).Elem()
		box := ui.Rect{
			X: float32(state.FieldByName("x").Float()), Y: float32(state.FieldByName("y").Float()),
			W: float32(state.FieldByName("w").Float()), H: float32(state.FieldByName("h").Float()),
		}
		details += fmt.Sprintf(" bounds=%+v", box)
		for parent := state.FieldByName("parent"); parent.Uint() != 0; parent = state.FieldByName("parent") {
			state = states.MapIndex(parent).Elem()
			if state.FieldByName("contentH").Float() > state.FieldByName("ch").Float() {
				return details + fmt.Sprintf(" scroll=(%g,%g) scrollClip=%+v", state.FieldByName("scrollX").Float(),
					state.FieldByName("scrollY").Float(), state.FieldByName("clipRect"))
			}
		}
		break
	}
	return details + " scroll unavailable"
}

func TestHGPreferenceSettingsPicksGenresAndClearsLearning(t *testing.T) {
	a, tt := newHGTestApp(t, &stubHGService{})
	h := a.ensureHG()
	for _, series := range []hg.Series{{ID: "fav", Category: "奇幻"}, {ID: "seen", Category: "武侠"}} {
		if err := h.hist.RecordProgress(series, hg.Episode{ID: series.ID + "-1"}, time.Second); err != nil {
			t.Fatal(err)
		}
		h.detailCache[series.ID] = &hgDetailCacheEntry{series: series, savedAt: time.Now()}
	}
	if _, err := h.hist.ToggleFavorite(hg.Series{ID: "fav"}); err != nil {
		t.Fatal(err)
	}
	a.openSettings(settingsChannels)
	tt.Frame()
	tt.Scroll(650, 475, 0, 700)
	if !tt.HasText("来自 2 部看过 / 收藏的剧") || !tt.HasText("奇幻 · 1 部剧 · 相对权重 100%") || !tt.HasText("武侠 · 1 部剧 · 相对权重 33%") {
		t.Fatalf("learning bars or summary missing from %q", tt.Texts())
	}
	bars := ui.NewTester(func(c *ui.Context) {
		hgUILearningBars(c, a.hgUILearnedGenres())
	}, 600, 100)
	img := bars.Image()
	fill := onOff(pal.dark, ui.Hex("#f6493a"), ui.Hex("#c72f24"))
	barWidth := func(label string) int {
		bounds, ok := bars.Find(label)
		if !ok {
			t.Fatalf("missing learning row %q", label)
		}
		y := int(bounds.Y + bounds.H/2)
		var width int
		for x := int(bounds.X); x < int(bounds.X+bounds.W); x++ {
			pixel := img.RGBAAt(x, y)
			if pixel.R == fill.R && pixel.G == fill.G && pixel.B == fill.B {
				width++
			}
		}
		return width
	}
	full := barWidth("奇幻 · 1 部剧 · 相对权重 100%")
	third := barWidth("武侠 · 1 部剧 · 相对权重 33%")
	if full < 60 || third*3 < full-6 || third*3 > full+6 {
		t.Fatalf("rendered learning bar widths = %d and %d, want a 3:1 ratio", full, third)
	}

	clickHGPreferenceSetting(t, tt, "选择喜欢的类型")
	clickHGPreference(t, tt, "奇幻")
	clickHGPreference(t, tt, "都市")
	clickHGPreference(t, tt, "完成")
	if got := readHGPreferenceTest(t, a).Liked; !slices.Equal(got, []string{"奇幻", "都市"}) {
		t.Fatalf("liked genres after two selections: %v", got)
	}
	clickHGPreferenceSetting(t, tt, "移除 都市")
	clickHGPreferenceSetting(t, tt, "输入喜欢的类型")
	tt.Type("热血")
	tt.Key(0, ui.KeyEnter)
	if got := readHGPreferenceTest(t, a).Liked; !slices.Equal(got, []string{"奇幻", "热血"}) {
		t.Fatalf("liked genres after chip removal and manual add: %v", got)
	}

	clickHGPreferenceSetting(t, tt, "选择不想看的类型")
	clickHGPreference(t, tt, "奇幻")
	tt.Key(0, ui.KeyEscape)
	clickHGPreferenceSetting(t, tt, "输入喜欢的类型")
	tt.Type("奇幻")
	tt.Key(0, ui.KeyEnter)
	got := readHGPreferenceTest(t, a)
	if !slices.Equal(got.Liked, []string{"热血"}) || !slices.Equal(got.Disliked, []string{"奇幻"}) {
		t.Fatalf("disliked genre must take precedence: %+v", got)
	}

	tt.Scroll(650, 475, 0, 700)
	clickHGPreferenceSetting(t, tt, "清空…")
	if tt.HasText("暂无学习记录") {
		t.Fatal("learning cleared before confirmation")
	}
	clickHGPreferenceSetting(t, tt, "确认清空")
	if !tt.HasText("暂无学习记录") || tt.HasText("来自 2 部看过 / 收藏的剧") {
		t.Fatalf("learning view did not reset: %q", tt.Texts())
	}
	got = readHGPreferenceTest(t, a)
	if !slices.Equal(got.Liked, []string{"热血"}) || !slices.Equal(got.Disliked, []string{"奇幻"}) {
		t.Fatalf("clearing learning changed explicit genres: %+v", got)
	}
	if _, ok := h.hist.Get("seen"); !ok || len(h.hist.Favorites()) != 1 {
		t.Fatal("clearing learning changed history or favorites")
	}
}

func clickHGPreference(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

func readHGPreferenceTest(t *testing.T, a *app) hg.FeedPreferences {
	t.Helper()
	prefs, err := hg.ReadFeedPreferences(a.hgDir())
	if err != nil {
		t.Fatal(err)
	}
	return prefs
}
