package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hg"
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
		playbackSpeeds:  map[string]float64{"douyin": 1.25, "hongguo": 1.5},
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
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"autoUpdate":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.autoNext || a.dmOff || a.volume != 1 || a.speed != 1 {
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
	if err := tt.Click("关于"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("开发版") || tt.HasText("检查更新") || tt.HasText("自动检查更新") || tt.HasText("播完自动下一个") {
		t.Fatalf("关于 page: %q", tt.Texts())
	}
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
	if a.speed != 2 || math.Float64frombits(a.speedBits.Load()) != 2 {
		t.Fatalf("Douyin playback speed: %v", a.speed)
	}
	a.setVolume(0.4, false) // as the bar's volume
	a.setDanmakuStyle(danmakuStyle{Speed: 0.75, Size: 21, Weight: dmWeightNormal, Stroke: dmStrokeThick, Opacity: 0.75, Area: 0.75})
	tt.Frame()
	b, err := os.ReadFile(file)
	if strings.Contains(string(b), `"autoUpdate"`) {
		t.Fatalf("legacy update setting persisted: %s", b)
	}
	if err != nil || !strings.Contains(string(b), `"autoNext": true`) || !strings.Contains(string(b), `"volume": 0.4`) || !strings.Contains(string(b), `"danmakuStroke": "thick"`) || !strings.Contains(string(b), `"danmakuWeight": 500`) || !strings.Contains(string(b), `"danmakuArea": 0.75`) {
		t.Fatalf("written: %s, %v", b, err)
	}
	next := &app{}
	next.loadSettings(file)
	if !next.autoNext || next.volume != 0.4 || next.speed != 2 || next.dmOff {
		t.Fatalf("read back: %+v", next.current())
	}
	if got := next.danmakuStyle(); got.Speed != 0.75 || got.Size != 21 || got.Weight != dmWeightNormal || got.Stroke != dmStrokeThick || got.Opacity != 0.75 || got.Area != 0.75 {
		t.Fatalf("danmaku style read back: %+v", got)
	}
}

// ⌘⇧] makes the window see-through for watching over other work (#15),
// pinning it, up to 70%; ⌘⇧[ takes it back; the next launch has it again.
func TestSeeThroughKeys(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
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
	file := filepath.Join(t.TempDir(), "settings.json")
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
	if err := tt.Click("窗口透明度"); err != nil {
		t.Fatal(err)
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
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	for _, speed := range speeds {
		a.setSpeed(speed)
		a.saveSettings()
		next := &app{}
		next.loadSettings(file)
		if next.speed != speed || math.Float64frombits(next.speedBits.Load()) != speed {
			t.Fatalf("speed %v read back as %v", speed, next.speed)
		}
	}
}

func TestPlaybackSpeedPerMode(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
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
	a.setSpeed(2)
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
		a.setSpeed(choice.speed)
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

// Missing, legacy global and invalid choices default to 1x independently.
func TestLoadPlaybackSpeed(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
		want float64
	}{
		{"missing", `{}`, 1},
		{"legacy global", `{"mode":"hongguo","playbackSpeed":2}`, 1},
		{"other mode", `{"mode":"hongguo","playbackSpeeds":{"douyin":2}}`, 1},
		{"zero", `{"playbackSpeeds":{"douyin":0}}`, 1},
		{"negative", `{"playbackSpeeds":{"douyin":-2}}`, 1},
		{"unsupported", `{"playbackSpeeds":{"douyin":3}}`, 1},
		{"double", `{"mode":"hongguo","playbackSpeed":1.5,"playbackSpeeds":{"hongguo":2}}`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(file, []byte(tc.json), 0o600); err != nil {
				t.Fatal(err)
			}
			a := &app{}
			a.loadSettings(file)
			if a.speed != tc.want || math.Float64frombits(a.speedBits.Load()) != tc.want {
				t.Fatalf("speed: got %v, want %v", a.speed, tc.want)
			}
		})
	}
	for _, speed := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(fmt.Sprint(speed), func(t *testing.T) {
			a := &app{}
			a.setSpeed(speed)
			if a.speed != 1 || math.Float64frombits(a.speedBits.Load()) != 1 {
				t.Fatalf("invalid speed reached players: %v", a.speed)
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
