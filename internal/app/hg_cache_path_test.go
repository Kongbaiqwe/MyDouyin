package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/testutil"
)

// newHGCacheTestApp lays out the two default system folders and returns an
// app loaded from settings.json in the profile one.
func newHGCacheTestApp(t *testing.T) (*app, string, string, string) {
	t.Helper()
	root := testutil.PersistentTempDir(t)
	profile := filepath.Join(root, "roaming", "Douyin")
	cache := filepath.Join(root, "local", "Douyin")
	for _, dir := range []string{profile, cache} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	settingsPath := filepath.Join(profile, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"mode":"hongguo"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{cacheDir: cache}
	a.loadSettings(settingsPath)
	return a, profile, cache, root
}

func writeHGCacheTestFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Changing the folder moves the seven profile files, the three discover
// snapshots and a restore-queue file, while unrelated files stay put.
func TestHGChangeDataDirMigratesAllCacheFiles(t *testing.T) {
	a, profile, cache, root := newHGCacheTestApp(t)
	profileBodies := map[string]string{
		"hongguo-history.json":       `{"entries":[{"series_id":"1"}]}`,
		"hongguo-reservations.json":  `{"entries":[]}`,
		"hongguo-preferences.json":   `{"strength":"strong"}`,
		"hongguo-learning.json":      `{"skips":[]}`,
		"hongguo-session.json":       `{"cookie":"x"}`,
		"hongguo-device.json":        `{"device_id":"d"}`,
		"hongguo-device-remote.json": `{"device_id":"r"}`,
	}
	for name, body := range profileBodies {
		writeHGCacheTestFile(t, profile, name, body)
	}
	cacheBodies := map[string]string{
		"hg-discover.json":       `{"channel":"推荐"}`,
		"hg-discover-live.json":  `{"channel":"真人剧"}`,
		"hg-discover-comic.json": `{"channel":"漫剧"}`,
		// The parallel restore-queue change persists this when it lands.
		"hg-feed-restore.json": `{"queue":["1","2"]}`,
	}
	for name, body := range cacheBodies {
		writeHGCacheTestFile(t, cache, name, body)
	}
	// Not ours: settings, the Douyin cache, and an in-flight temp file.
	writeHGCacheTestFile(t, profile, "hub.json", `{"events":[]}`)
	writeHGCacheTestFile(t, cache, "orbit-picks.json", `{"videos":[]}`)
	writeHGCacheTestFile(t, profile, ".hongguo-123", "temp")

	target := filepath.Join(root, "install", "data")
	a.changeHGDataDir(target)

	if !strings.Contains(a.toast, "已迁移到") {
		t.Fatalf("toast = %q", a.toast)
	}
	for name, body := range profileBodies {
		got, err := os.ReadFile(filepath.Join(target, name))
		if err != nil || string(got) != body {
			t.Fatalf("%s at target = %q, %v; want %q", name, got, err, body)
		}
		if _, err := os.Stat(filepath.Join(profile, name)); !os.IsNotExist(err) {
			t.Fatalf("%s still in the old profile folder", name)
		}
	}
	for name, body := range cacheBodies {
		got, err := os.ReadFile(filepath.Join(target, name))
		if err != nil || string(got) != body {
			t.Fatalf("%s at target = %q, %v; want %q", name, got, err, body)
		}
		if _, err := os.Stat(filepath.Join(cache, name)); !os.IsNotExist(err) {
			t.Fatalf("%s still in the old cache folder", name)
		}
	}
	if _, err := os.Stat(filepath.Join(profile, "hub.json")); err != nil {
		t.Fatal("hub.json should not move")
	}
	if _, err := os.Stat(filepath.Join(cache, "orbit-picks.json")); err != nil {
		t.Fatal("orbit-picks.json should not move")
	}
	if _, err := os.Stat(filepath.Join(profile, ".hongguo-123")); err != nil {
		t.Fatal("a dot-prefixed temp file should not move")
	}
	if a.hgConfiguredDataDir() != target || a.hgDir() != target || a.hgCacheDir() != target {
		t.Fatalf("path not switched: configured %q, dir %q, cache %q", a.hgConfiguredDataDir(), a.hgDir(), a.hgCacheDir())
	}
	if got := a.hgDiscoverCachePath(hgDiscoverChannels[0]); got != filepath.Join(target, "hg-discover.json") {
		t.Fatalf("discover path = %q", got)
	}
	b, err := os.ReadFile(a.settingsFile)
	if err != nil {
		t.Fatal(err)
	}
	var saved settings
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.HGDataDir != target {
		t.Fatalf("settings hgDataDir = %q, want %q", saved.HGDataDir, target)
	}
	if _, err := os.Stat(filepath.Join(target, ".hg-migrate-")); !os.IsNotExist(err) {
		t.Fatal("staging folder left behind")
	}
	if _, err := os.Stat(filepath.Join(target, "settings.json")); !os.IsNotExist(err) {
		t.Fatal("settings.json itself should stay in the profile folder")
	}
	if _, err := os.Stat(filepath.Join(profile, "settings.json")); err != nil {
		t.Fatalf("settings.json left its folder: %v", err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A target file that differs aborts the whole move: no half-migrated folder,
// no changed setting, and the old files stay.
func TestHGChangeDataDirConflictRollsBack(t *testing.T) {
	a, profile, cache, root := newHGCacheTestApp(t)
	writeHGCacheTestFile(t, profile, "hongguo-history.json", "old profile history")
	writeHGCacheTestFile(t, cache, "hg-discover.json", "old discover")

	target := filepath.Join(root, "existing")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	writeHGCacheTestFile(t, target, "hongguo-history.json", "different history")

	a.changeHGDataDir(target)

	if !strings.Contains(a.toast, "迁移失败") {
		t.Fatalf("toast = %q", a.toast)
	}
	if got := string(mustRead(t, filepath.Join(target, "hongguo-history.json"))); got != "different history" {
		t.Fatalf("target file was overwritten: %q", got)
	}
	if _, err := os.Stat(filepath.Join(target, "hg-discover.json")); !os.IsNotExist(err) {
		t.Fatal("a partial copy was left in the target")
	}
	if got := string(mustRead(t, filepath.Join(profile, "hongguo-history.json"))); got != "old profile history" {
		t.Fatalf("old history changed: %q", got)
	}
	if got := string(mustRead(t, filepath.Join(cache, "hg-discover.json"))); got != "old discover" {
		t.Fatalf("old discover changed: %q", got)
	}
	if a.hgConfiguredDataDir() != "" {
		t.Fatalf("setting changed to %q", a.hgConfiguredDataDir())
	}
}

// If settings cannot be written after the copies are verified, the copies
// are removed and the old files and setting remain.
func TestHGChangeDataDirSettingsFailureRollsBack(t *testing.T) {
	a, profile, cache, root := newHGCacheTestApp(t)
	writeHGCacheTestFile(t, profile, "hongguo-history.json", "history")
	writeHGCacheTestFile(t, cache, "hg-discover.json", "discover")
	// Make the atomic settings write fail at its temporary path.
	if err := os.MkdirAll(a.settingsFile+".tmp", 0o755); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(root, "install", "data")
	a.changeHGDataDir(target)

	if !strings.Contains(a.toast, "设置没有写成功") {
		t.Fatalf("toast = %q", a.toast)
	}
	if got := string(mustRead(t, filepath.Join(profile, "hongguo-history.json"))); got != "history" {
		t.Fatalf("old history changed: %q", got)
	}
	if got := string(mustRead(t, filepath.Join(cache, "hg-discover.json"))); got != "discover" {
		t.Fatalf("old discover changed: %q", got)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("an empty target folder was left behind")
	}
	if a.hgConfiguredDataDir() != "" {
		t.Fatalf("setting changed to %q", a.hgConfiguredDataDir())
	}
}

// A recorded folder that no longer exists falls back to the default pair of
// system folders, and the setting is kept so it can recover if it returns.
func TestHGCacheDirFallsBackWhenCustomFolderIsGone(t *testing.T) {
	root := testutil.PersistentTempDir(t)
	profile := filepath.Join(root, "roaming", "Douyin")
	cache := filepath.Join(root, "local", "Douyin")
	for _, dir := range []string{profile, cache} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	missing := filepath.Join(root, "uninstalled", "data")
	settingsPath := filepath.Join(profile, "settings.json")
	body, _ := json.Marshal(settings{HGDataDir: missing})
	if err := os.WriteFile(settingsPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{cacheDir: cache}
	a.loadSettings(settingsPath)

	if a.hgConfiguredDataDir() != missing {
		t.Fatalf("configured = %q, want the recorded folder", a.hgConfiguredDataDir())
	}
	if a.hgDataRoot() != "" || a.hgDir() != profile || a.hgCacheDir() != cache {
		t.Fatalf("fallback: root %q, dir %q, cache %q", a.hgDataRoot(), a.hgDir(), a.hgCacheDir())
	}
	if got := a.hgDiscoverCachePath(hgDiscoverChannels[0]); got != filepath.Join(cache, "hg-discover.json") {
		t.Fatalf("discover path = %q", got)
	}
	if !strings.Contains(a.toast, "已回落到默认位置") {
		t.Fatalf("toast = %q", a.toast)
	}
	if a.current().HGDataDir != missing {
		t.Fatal("the recorded folder was erased from settings")
	}
}

// The picker starts at data beside the executable, derived at runtime.
func TestHGDefaultInstallDataDir(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a := &app{}
	want := filepath.Join(filepath.Dir(exe), hgDataFolderName)
	if got := a.hgDefaultInstallDataDir(); got != want {
		t.Fatalf("default install data dir = %q, want %q", got, want)
	}
}

// The 红果 settings show the current path read-only with a 更改… button,
// between 签名服务 and 本地推荐.
func TestHGCacheSettingsRow(t *testing.T) {
	a, tt := newHGTestApp(t, &stubHGService{})
	a.openSettings(settingsChannels)
	tt.Frame()

	if !tt.HasText("本地缓存") || !tt.HasText("位置") || !tt.HasText("更改…") {
		t.Fatalf("cache card missing: %q", tt.Texts())
	}
	if !tt.HasText(filepath.Dir(a.settingsFile)) {
		t.Fatalf("default profile path missing: %q", tt.Texts())
	}
	custom := filepath.Join(t.TempDir(), "hg-data")
	if err := os.MkdirAll(custom, 0o755); err != nil {
		t.Fatal(err)
	}
	a.setHGConfiguredDataDir(custom)
	tt.Frame()
	if !tt.HasText(custom) {
		t.Fatalf("custom path missing: %q", tt.Texts())
	}
}
