package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/testutil"
	"douyin/internal/tiktok"
	"douyin/internal/yt"
)

func BenchmarkSaveUnchangedSettings(b *testing.B) {
	a := &app{
		settingsFile:    filepath.Join(b.TempDir(), "settings.json"),
		hgDirect:        true,
		dmMergeOff:      true,
		subtitlesOff:    true,
		subTranslateOff: true,
		speeds:          [modeCount]float64{modeDouyin: 1.25, modeHongguo: 1.5},
	}
	a.saved = a.current()
	b.ReportAllocs()
	for b.Loop() {
		a.saveSettings()
	}
}

// The settings start from the defaults, open from the dock, take a
// switch, and are written once changed, as the bar's changes are; the next
// launch reads them back.
func TestSettings(t *testing.T) {
	file := filepath.Join(testutil.PersistentTempDir(t), "settings.json")
	if err := os.WriteFile(file, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.autoNext || a.dmOff || a.volume != 1 || a.speedOf(a.mode) != 1 || !a.upd.auto {
		t.Fatalf("defaults: %+v", a.current())
	}
	tt := newTester(a)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || !tt.HasText("播完自动下一个") || !tt.HasText("清晰度") || !tt.HasText("倍速") {
		t.Fatalf("dialog: %q", tt.Texts())
	}
	// Each page shows alone, chosen at the side.
	if err := tt.Click("更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("开发版") || tt.HasText("检查更新") || tt.HasText("自动检查更新") || tt.HasText("播完自动下一个") {
		t.Fatalf("更新 page: %q", tt.Texts())
	}
	a.upd.check = func(context.Context) (*release, error) { return nil, nil }
	tt.Frame()
	if !tt.HasText("检查更新") || !tt.HasText("自动检查更新") {
		t.Fatalf("enabled 更新 page: %q", tt.Texts())
	}
	if err := tt.Click("自动检查更新开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("播放"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("连播开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("倍速选择"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("2x"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.speedOf(a.mode) != 2 || math.Float64frombits(a.speedBits.Load()) != 2 {
		t.Fatalf("Douyin playback speed: %v", a.speedOf(a.mode))
	}
	a.setVolume(0.4, false) // as the bar's volume
	a.setDanmakuStyle(danmakuStyle{Speed: 0.75, Size: 21, Weight: dmWeightNormal, Stroke: dmStrokeThick, Opacity: 0.75, Area: 0.75})
	tt.Frame()
	b, err := os.ReadFile(file)
	if !strings.Contains(string(b), `"autoUpdate": false`) {
		t.Fatalf("update setting missing: %s", b)
	}
	if err != nil || !strings.Contains(string(b), `"autoNext": true`) || !strings.Contains(string(b), `"volume": 0.4`) || !strings.Contains(string(b), `"danmakuStroke": "thick"`) || !strings.Contains(string(b), `"danmakuWeight": 500`) || !strings.Contains(string(b), `"danmakuArea": 0.75`) {
		t.Fatalf("written: %s, %v", b, err)
	}
	next := &app{}
	next.loadSettings(file)
	if !next.autoNext || next.volume != 0.4 || next.speedOf(next.mode) != 2 || next.dmOff || next.upd.auto {
		t.Fatalf("read back: %+v", next.current())
	}
	if got := next.danmakuStyle(); got.Speed != 0.75 || got.Size != 21 || got.Weight != dmWeightNormal || got.Stroke != dmStrokeThick || got.Opacity != 0.75 || got.Area != 0.75 {
		t.Fatalf("danmaku style read back: %+v", got)
	}
}

// ⌘⇧] makes the window see-through for watching over other work (#15),
// pinning it, up to 70%; ⌘⇧[ takes it back; the next launch has it again.
func TestSeeThroughKeys(t *testing.T) {
	file := filepath.Join(testutil.PersistentTempDir(t), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	tt := newTester(a)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	tt.Frame()
	if !a.alwaysOnTop || !tt.HasText("透明度 10%") {
		t.Fatalf("after ⌘⇧]: pinned %v, texts %q", a.alwaysOnTop, tt.Texts())
	}
	for range 9 {
		tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketLeft)
	tt.Frame()
	if !tt.HasText("透明度 60%") {
		t.Fatalf("past the most see-through and one back: texts %q, want 透明度 60%%", tt.Texts())
	}
	next := &app{}
	next.loadSettings(file)
	if next.seeThrough != 0.6 {
		t.Fatalf("read back: %v, want 0.6", next.seeThrough)
	}
}

// The pin button's context menu picks a 透明度 and pins the window; 不透明
// takes it back. The settings' slider sets it without pinning.
func TestSeeThroughMenuAndSlider(t *testing.T) {
	file := filepath.Join(testutil.PersistentTempDir(t), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	tt := newTester(a)
	if err := tt.RightClick("窗口置顶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := fmt.Sprint(tt.Menu()); got != "[不透明 透明度 20% 透明度 40% 透明度 60%]" {
		t.Fatalf("pin menu: %s", got)
	}
	if err := tt.ChooseMenuItem("透明度 40%"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !a.alwaysOnTop || a.seeThrough != 0.4 {
		t.Fatalf("after 透明度 40%%: pinned %v, see-through %v", a.alwaysOnTop, a.seeThrough)
	}
	if err := tt.RightClick("取消置顶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("不透明"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.seeThrough != 0 {
		t.Fatalf("after 不透明: see-through %v", a.seeThrough)
	}

	a.alwaysOnTop = false
	a.openSettings(settingsPlay)
	tt.Frame()
	if !tt.HasText("透明度") || !tt.HasText("0%") {
		t.Fatalf("settings 窗口 group: %q", tt.Texts())
	}
	// Under the fold of a short window: scrolled to, as by hand.
	page, _ := tt.Find("窗口")
	for i := 0; ; i++ {
		err := tt.Click("窗口透明度")
		if err == nil {
			break
		}
		if i == 10 {
			t.Fatal(err)
		}
		tt.Wheel(page.X+300, 430, 0, 170)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
	}
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	if a.seeThrough != maxSeeThrough || a.alwaysOnTop || !tt.HasText("70%") {
		t.Fatalf("slider at its end: see-through %v, pinned %v", a.seeThrough, a.alwaysOnTop)
	}
	next := &app{}
	next.loadSettings(file)
	if next.seeThrough != maxSeeThrough {
		t.Fatalf("read back: %v", next.seeThrough)
	}
}

// Changing only the bar's playback speed must save it for the next launch,
// including returning to normal speed after choosing 2x.
func TestPlaybackSpeedSettings(t *testing.T) {
	file := filepath.Join(testutil.PersistentTempDir(t), "settings.json")
	a := &app{}
	a.loadSettings(file)
	for _, speed := range speeds {
		a.setSpeed(a.mode, speed)
		a.saveSettings()
		next := &app{}
		next.loadSettings(file)
		if next.speedOf(next.mode) != speed || math.Float64frombits(next.speedBits.Load()) != speed {
			t.Fatalf("speed %v read back as %v", speed, next.speedOf(next.mode))
		}
	}
}

func TestPlaybackSpeedPerMode(t *testing.T) {
	file := filepath.Join(testutil.PersistentTempDir(t), "settings.json")
	newApp := func() *app {
		a := withRoots(&app{
			pages:          []*page{stub("推荐", 0)},
			posted:         make(chan func(), 64),
			tt:             &tiktok.Client{},
			ttFeed:         stub("For You", 0),
			newHGService:   func(hg.Config) (hg.Service, error) { return &fakeHGService{}, nil },
			newBiliService: func(bili.Config) bili.Service { return &stubBiliService{} },
			newYTService:   func(yt.Config) yt.Service { return &stubYTService{} },
		})
		a.loadSettings(file)
		return a
	}
	check := func(a *app, mode appMode, want float64) {
		t.Helper()
		if a.mode != mode || a.playSpeed() != want || a.rate() != want {
			t.Fatalf("want %s at %gx, got %s at %gx (effective %gx)", mode, want, a.mode, a.playSpeed(), a.rate())
		}
	}
	a := newApp()
	a.switchMode(modeHongguo)
	check(a, modeHongguo, 1)
	a.setSpeed(a.mode, 2)
	a.saveSettings()
	a.switchMode(modeDouyin)
	check(a, modeDouyin, 1)
	a.switchMode(modeHongguo)
	check(a, modeHongguo, 2)

	choices := []struct {
		mode  appMode
		speed float64
	}{
		{modeDouyin, 1.5},
		{modeTikTok, 1.25},
		{modeBili, 0.75},
		{modeYouTube, 1.5},
	}
	for _, choice := range choices {
		a.switchMode(choice.mode)
		check(a, choice.mode, 1)
		a.setSpeed(a.mode, choice.speed)
		a.saveSettings()
	}
	// A held 2x shortcut must end when leaving the current mode.
	a.fwd = forward{held: true, boosted: true}
	a.applyRate()
	a.switchMode(modeBili)
	check(a, modeBili, 0.75)
	a.switchMode(modeHongguo)
	check(a, modeHongguo, 2)

	next := newApp()
	check(next, modeHongguo, 2)
	for _, choice := range choices {
		next.switchMode(choice.mode)
		check(next, choice.mode, choice.speed)
	}
}

// 调速步进 is chosen in 设置 → 播放 and kept for the next launch; a speed the
// keys set between the presets shows in 全局倍速 as it is.
func TestSpeedStepSetting(t *testing.T) {
	file := filepath.Join(testutil.PersistentTempDir(t), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.playSpeedStep() != 0.25 {
		t.Fatalf("default step %g", a.playSpeedStep())
	}
	a.setSpeed(a.mode, 1.25)
	a.openSettings(settingsPlay)
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("1.25x") {
		t.Fatalf("倍速 at 1.25x: %q", tt.Texts())
	}
	for attempt := 0; ; attempt++ {
		if err := tt.Click("调速步进选择"); err == nil {
			break
		} else if attempt == 10 {
			t.Fatal(err)
		}
		tt.Wheel(650, 430, 0, 100)
		tt.Advance(300 * time.Millisecond)
	}
	tt.Frame()
	if err := tt.Click("0.5x"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	next := &app{}
	next.loadSettings(file)
	if next.playSpeedStep() != 0.5 || next.speedOf(next.mode) != 1.25 {
		t.Fatalf("read back: step %g speed %g", next.playSpeedStep(), next.speedOf(next.mode))
	}
	if err := os.WriteFile(file, []byte(`{"speedStep":0.3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	next.loadSettings(file)
	if next.playSpeedStep() != 0.25 {
		t.Fatalf("unknown step read as %g", next.playSpeedStep())
	}
}

// 快捷键 binds a key as it is pressed: a modifier alone waits, a key the app
// keeps is refused, one another action has asks to 交换, and Esc cancels
// without closing 设置. Only the changed keys are saved, read back on the next
// launch, until 恢复默认.
func TestKeyBindingSettings(t *testing.T) {
	file := filepath.Join(testutil.PersistentTempDir(t), "settings.json")
	if err := os.WriteFile(file, []byte(`{"keyBindings":{"fullscreen":"Bogus+H","theater":"T","gone":"K"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if got := a.bound(actTheater).combos; len(got) != 1 || got[0] != (keyCombo{0, ui.KeyT}) {
		t.Fatalf("theater read as %v", got)
	}
	if got := a.bound(actFullscreen).combos; got[0] != (keyCombo{0, ui.KeyH}) || len(a.keyOverrides) != 1 {
		t.Fatalf("an invalid binding: fullscreen %v, overrides %v", got, a.keyOverrides)
	}

	a.openSettings(settingsKeys)
	tt := newTester(a)
	tt.Frame()
	clickScrolledIntoView(t, a, tt, "修改加速的快捷键")
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyUnknown)
	tt.Key(0, ui.KeyW)
	tt.Frame()
	if a.keyRec == nil || !tt.HasText("W 留给了「上一个/下一个」") {
		t.Fatalf("W while recording: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if !tt.HasText("J 已用于「清屏」") {
		t.Fatalf("J while recording: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.keyRec != nil || !a.settingsOpen || a.bound(actSpeedUp).name != "]" {
		t.Fatalf("Esc at 交换: recording %v, 设置 open %v", a.keyRec, a.settingsOpen)
	}
	clickScrolledIntoView(t, a, tt, "修改加速的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if err := tt.Click("交换"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.keyRec != nil || a.bound(actSpeedUp).name != "J" || a.bound(actClear).name != "]" {
		t.Fatalf("after 交换: 加速 %q, 清屏 %q", a.bound(actSpeedUp).name, a.bound(actClear).name)
	}

	clickScrolledIntoView(t, a, tt, "修改减速的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.keyRec != nil || !a.settingsOpen || a.bound(actSpeedDown).name != "[" {
		t.Fatalf("Esc: recording %v, 设置 open %v", a.keyRec, a.settingsOpen)
	}

	next := &app{}
	next.loadSettings(file)
	if next.bound(actSpeedUp).name != "J" || next.bound(actClear).name != "]" || next.bound(actTheater).name != "T" {
		t.Fatalf("read back: %v", next.keyOverrides)
	}

	clickScrolledIntoView(t, a, tt, "恢复默认")
	tt.Frame()
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "keyBindings") || a.bound(actSpeedUp).name != "]" {
		t.Fatalf("after 恢复默认: %s", b)
	}

	// Keys with ⌘ (Ctrl off macOS) can be bound, but for the window's and
	// the system's own (#48).
	tt.Scroll(550, 200, 0, -5000) // back to the top of 快捷键
	tt.Advance(time.Second)
	tt.Frame()
	clickScrolledIntoView(t, a, tt, "修改清屏的快捷键")
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if !tt.HasText("留给了「窗口快捷键」") {
		t.Fatalf("⌘1 while recording: %q", tt.Texts())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	tt.Frame()
	if a.keyRec != nil || a.bound(actClear).combos[0] != (keyCombo{ui.Cmd | ui.Shift, ui.KeyJ}) {
		t.Fatalf("⌘⇧J while recording: 清屏 %q, %q", a.bound(actClear).name, tt.Texts())
	}

	// 老板键 has no key until one is bound, and only one another app's
	// typing cannot need: with Ctrl, Alt or ⌘, or an F key.
	if a.bound(actBoss).name != "未设置" {
		t.Fatalf("老板键 by default: %q", a.bound(actBoss).name)
	}
	clickScrolledIntoView(t, a, tt, "修改老板键的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyB)
	tt.Frame()
	if a.keyRec == nil || !tt.HasText("老板键在别的程序里也生效") {
		t.Fatalf("B for 老板键: %q", tt.Texts())
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyB)
	tt.Frame()
	if a.keyRec != nil || a.bound(actBoss).combos[0].accelerator() != "Ctrl+Alt+B" {
		t.Fatalf("Ctrl+Alt+B for 老板键: %v", a.bound(actBoss).combos)
	}
	again := &app{}
	again.loadSettings(file)
	if again.bound(actBoss).name != a.bound(actBoss).name {
		t.Fatalf("老板键 read back as %q", again.bound(actBoss).name)
	}
	clickScrolledIntoView(t, a, tt, "修改老板键的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if a.keyRec != nil || a.bound(actBoss).name != "未设置" {
		t.Fatalf("⌫ for 老板键: %q", a.bound(actBoss).name)
	}
	clickScrolledIntoView(t, a, tt, "恢复默认")
	tt.Frame()

	// Rebinding a global player key onto X must swap both Douyin's X and
	// Hongguo's X so neither disjoint mode stays in conflict with it.
	a.bindKey(actSpeedUp, keyCombo{0, ui.KeyX})
	if a.bound(actSpeedUp).name != "X" || a.bound(actComments).name != "]" || a.bound(actHGComments).name != "]" {
		t.Fatalf("swap across disjoint scopes: speedUp=%q comments=%q hgComments=%q",
			a.bound(actSpeedUp).name, a.bound(actComments).name, a.bound(actHGComments).name)
	}
}

// Existing settings without a speed stay at 1x; invalid values cannot reach
// the audio/video players, and any other speed is kept within 0.25x to 4x.
func TestLoadPlaybackSpeed(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
		want float64
	}{
		{"missing", `{}`, 1},
		{"legacy global", `{"mode":"hongguo","playbackSpeed":2}`, 2},
		{"other mode", `{"mode":"hongguo","playbackSpeeds":{"douyin":2}}`, 1},
		{"zero", `{"playbackSpeeds":{"douyin":0}}`, 1},
		{"negative", `{"playbackSpeeds":{"douyin":-2}}`, 1},
		{"between presets", `{"playbackSpeeds":{"douyin":3}}`, 3},
		{"too fast", `{"playbackSpeeds":{"douyin":9}}`, maxSpeed},
		{"hundredths", `{"playbackSpeeds":{"douyin":1.234}}`, 1.23},
		{"double", `{"mode":"hongguo","playbackSpeed":1.5,"playbackSpeeds":{"hongguo":2}}`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(testutil.PersistentTempDir(t), "settings.json")
			if err := os.WriteFile(file, []byte(tc.json), 0o600); err != nil {
				t.Fatal(err)
			}
			a := &app{}
			a.loadSettings(file)
			if a.speedOf(a.mode) != tc.want || math.Float64frombits(a.speedBits.Load()) != tc.want {
				t.Fatalf("speed: got %v, want %v", a.speedOf(a.mode), tc.want)
			}
		})
	}
	for _, speed := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(fmt.Sprint(speed), func(t *testing.T) {
			a := &app{}
			a.setSpeed(a.mode, speed)
			if a.speedOf(a.mode) != 1 || math.Float64frombits(a.speedBits.Load()) != 1 {
				t.Fatalf("invalid speed reached players: %v", a.speedOf(a.mode))
			}
		})
	}
}

// Logged out, the dock and the settings offer the login; logged in, the
// settings name the account and offer to log out, and the dock does not.
func TestLoginEntries(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("登录") {
		t.Fatalf("logged out dock: %q", tt.Texts())
	}
	openAccount := func() {
		a.settingsOpen = true
		tt.Frame()
		if err := tt.Click("账号"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	openAccount()
	if !tt.HasText("没登录") || !tt.HasText("扫码登录") {
		t.Fatalf("logged out settings: %q", tt.Texts())
	}
	a.signedIn, a.me, a.settingsOpen = true, dy.User{Name: "小明"}, false
	tt.Frame()
	if tt.HasText("登录") {
		t.Fatalf("logged in dock: %q", tt.Texts())
	}
	openAccount()
	if !tt.HasText("小明") || !tt.HasText("退出登录") || tt.HasText("扫码登录") {
		t.Fatalf("logged in settings: %q", tt.Texts())
	}
}

// The login shows natively: the code's place and how the scan goes, a way
// out, and no page of Douyin's.
func TestLoginPanel(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	a.loginOpen, a.login = true, login{status: "已扫码，请在手机上确认登录"}
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("扫码登录抖音") || !tt.HasText("已扫码，请在手机上确认登录") {
		t.Fatalf("panel: %q", tt.Texts())
	}
	if err := tt.Click("以后再说"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.loginOpen || tt.HasText("扫码登录抖音") {
		t.Fatal("以后再说 left it open")
	}
}

// Settings dropdown popups must paint an opaque panel background even though
// the window theme leaves Background transparent for the native video layer.
func TestSettingsSelectPopupBackgroundOpaque(t *testing.T) {
	for _, theme := range []string{"dark", "light"} {
		t.Run(theme, func(t *testing.T) {
			a := withRoots(&app{pages: []*page{stub("推荐", 1)}, settingsOpen: true})
			a.orbit.theme = theme
			tt := newTester(a)
			tt.Frame()
			if err := tt.Click("弹幕"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("弹幕描边"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("45°投影") || !tt.HasText("无") {
				t.Fatalf("select popup did not open: %q", tt.Texts())
			}
			// Sample the right side of the unselected "无" row inside the popup
			// panel, where the underlying "不透明度" select box sits behind it.
			r, ok := tt.Find("无")
			if !ok {
				t.Fatal("missing 无 option")
			}
			want := paletteFor(theme == "dark", modeDouyin).popover
			img := tt.Image()
			px := img.RGBAAt(int(r.X+r.W+24), int(r.Y+r.H/2))
			diff := func(a, b uint8) int {
				if a > b {
					return int(a - b)
				}
				return int(b - a)
			}
			if diff(px.R, want.R) > 3 || diff(px.G, want.G) > 3 || diff(px.B, want.B) > 3 || px.A != 255 {
				t.Fatalf("theme=%s select popup pixel at (%d,%d) = rgba(%d,%d,%d,%d), want opaque popover rgb(%d,%d,%d)",
					theme, int(r.X+r.W+24), int(r.Y+r.H/2), px.R, px.G, px.B, px.A, want.R, want.G, want.B)
			}
		})
	}
}

// In 红果 the account page is 红果's, not the Douyin login behind it.
func TestHongguoSettingsAccount(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}, mode: modeHongguo})
	tt := newTester(a)
	a.openSettings(settingsAccount)
	tt.Frame()
	if !tt.HasText("红果账号") {
		t.Fatalf("红果 account page: %q", tt.Texts())
	}
	for _, s := range []string{"抖音账号", "TikTok 账号"} {
		if tt.HasText(s) {
			t.Fatalf("红果 account page shows %s: %q", s, tt.Texts())
		}
	}
}

// clickScrolledIntoView scrolls 设置 until label can be clicked, as a long
// page needs.
func clickScrolledIntoView(t *testing.T, a *app, tt *ui.Tester, label string) {
	t.Helper()
	for range 40 {
		err := tt.Click(label)
		if err == nil {
			return
		}
		if msg := err.Error(); !strings.Contains(msg, "outside the window") && !strings.Contains(msg, "no visible area") {
			t.Fatal(err)
		}
		tt.Scroll(550, 200, 0, 80)
		tt.Advance(100 * time.Millisecond)
	drain:
		for {
			select {
			case fn := <-a.posted:
				fn()
			default:
				break drain
			}
		}
		tt.Frame()
	}
	t.Fatalf("could not scroll %q into view", label)
}

func TestVideoSheetKeepsReboundFullscreen(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	previous := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	previous.loadSettings(file)
	previous.bindKey(actFullscreen, keyCombo{0, ui.KeyF})
	previous.saveSettings()

	p := stub("推荐", 1)
	s := p.list[0]
	s.v = dy.Video{ID: "video", AuthorID: "author"}
	s.comments = &sheet{v: s.v, done: true}
	ready(t, s)
	a := withRoots(&app{pages: []*page{p}})
	a.loadSettings(file)
	tt := newTester(a)
	tt.Frame()
	tt.Key(0, ui.KeyF)
	tt.Frame()
	if !a.theater || a.sheet != nil {
		t.Fatal("F should enter fullscreen without opening the author panel")
	}
	tt.Key(0, ui.KeyH)
	tt.Frame()
	if a.sheet == nil || a.sheet.tab != sheetTabAuthor {
		t.Fatal("the swapped author key H did not open the panel")
	}
	tt.Key(0, ui.KeyH)
	tt.Frame()
	if a.sheet != nil || !a.theater {
		t.Fatal("H should close the panel and keep the player fullscreen")
	}
}
