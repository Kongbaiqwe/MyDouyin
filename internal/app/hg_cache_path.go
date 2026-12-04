package app

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// hgDataFolderName is the folder, inside the installation directory, that the
// 更改… button offers by default for 红果's local cache.
const hgDataFolderName = "data"

// hgCacheState is the cache path chosen at runtime. It lives outside the app
// struct because the data-path work in flight owns app.go; the struct is kept
// per app so tests and several windows do not share a path.
type hgCacheState struct {
	mu         sync.RWMutex
	configured string // as persisted; "" is the default pair of system folders
}

var (
	hgCacheStates   sync.Map // *app -> *hgCacheState
	hgCacheWriteMu  sync.RWMutex
	hgCachePickBusy atomic.Bool
)

// hgCacheStateFor returns a's path state, creating it on first use.
func (a *app) hgCacheStateFor() *hgCacheState {
	if st, ok := hgCacheStates.Load(a); ok {
		return st.(*hgCacheState)
	}
	st := &hgCacheState{}
	actual, _ := hgCacheStates.LoadOrStore(a, st)
	return actual.(*hgCacheState)
}

// hgConfiguredDataDir is the folder recorded in settings, "" for the default
// pair of system folders. It is safe to read from a background writer.
func (a *app) hgConfiguredDataDir() string {
	st := a.hgCacheStateFor()
	st.mu.RLock()
	defer st.mu.RUnlock()
	return strings.TrimSpace(st.configured)
}

func (a *app) setHGConfiguredDataDir(dir string) {
	st := a.hgCacheStateFor()
	st.mu.Lock()
	st.configured = strings.TrimSpace(dir)
	st.mu.Unlock()
}

// hgDataRoot is the recorded folder while it still exists, otherwise "" so
// callers fall back to the default system folders (a reinstall may have moved
// or removed the installation directory).
func (a *app) hgDataRoot() string {
	dir := a.hgConfiguredDataDir()
	if dir == "" {
		return ""
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return ""
	}
	return dir
}

// hgCacheDir is where 红果's own cache snapshots live: the chosen folder, or
// the shared local cache directory by default.
func (a *app) hgCacheDir() string {
	if dir := a.hgDataRoot(); dir != "" {
		return dir
	}
	return a.cacheDir
}

// hgDefaultProfileDir is the settings directory shared with Douyin, where
// 红果 keeps its profile, history and preferences until the user changes it.
func (a *app) hgDefaultProfileDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

// hgDefaultInstallDataDir is the folder offered in the picker: data beside
// the executable, derived at runtime rather than a fixed installation path.
func (a *app) hgDefaultInstallDataDir() string {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return ""
	}
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	return filepath.Join(filepath.Dir(exe), hgDataFolderName)
}

// hgCacheLocationNote is the read-only path shown in the settings: one folder
// when a custom one is active, both system folders otherwise.
func (a *app) hgCacheLocationNote() string {
	if dir := a.hgDataRoot(); dir != "" {
		return dir
	}
	var lines []string
	if dir := a.hgConfiguredDataDir(); dir != "" {
		lines = append(lines, "自定义目录不可用："+dir, "已回落到默认位置")
	}
	if dir := a.hgDefaultProfileDir(); dir != "" {
		lines = append(lines, "配置与登录态："+dir)
	}
	if dir := a.cacheDir; dir != "" {
		lines = append(lines, "缓存快照："+dir)
	}
	if len(lines) == 0 {
		return "未配置"
	}
	return strings.Join(lines, "\n")
}

// hgCacheSettingsRow is the 本地缓存 card's row in the 红果 settings.
func (a *app) hgCacheSettingsRow(c *ui.Context, row func(label, note string, control func())) {
	row("位置", a.hgCacheLocationNote(), func() {
		label := "更改…"
		if hgCachePickBusy.Load() {
			label = "选择中…"
		}
		b := ui.Button(c.Key("hg-data-dir-change"), label)
		if hgCachePickBusy.Load() {
			b.Disabled(true)
		} else if b.Clicked() {
			a.pickHGDataDir()
		}
	})
}

// pickHGDataDir opens the native folder picker, starting at the active custom
// folder or, by default, <installation directory>/data.
func (a *app) pickHGDataDir() {
	if !hgCachePickBusy.CompareAndSwap(false, true) {
		return
	}
	start := a.hgDataRoot()
	if start == "" {
		start = a.hgDefaultInstallDataDir()
	}
	if start != "" {
		// The native picker cannot land on a folder that does not exist yet.
		_ = os.MkdirAll(start, 0o755)
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            win,
			Title:             "选择红果本地缓存文件夹",
			DefaultPath:       start,
			Directory:         true,
			CreateDirectories: true,
		})
		a.post(func() {
			hgCachePickBusy.Store(false)
			if err != nil {
				a.toast = "打开文件夹选择失败：" + err.Error()
				return
			}
			if len(paths) == 0 {
				return
			}
			a.changeHGDataDir(paths[0])
		})
	}()
}

// hgDataMigration is one change of cache folder: the files staged and placed
// in the target, and the old files to remove after the settings are committed.
type hgDataMigration struct {
	target  string
	staging string
	newDir  bool
	copied  int
	reused  int
	placed  []string
	sources []string
}

// rollback removes every trace of a failed migration from the target while
// leaving the old files and the old settings untouched.
func (m *hgDataMigration) rollback() {
	for _, path := range m.placed {
		_ = os.Remove(path)
	}
	if m.staging != "" {
		_ = os.RemoveAll(m.staging)
	}
	if m.newDir {
		_ = os.Remove(m.target) // only succeeds when left empty
	}
}

// removeSources deletes the old copies once the new folder and settings are
// committed. No backup is kept: every copy was checked by size and SHA-256
// before the switch, so the old files are duplicates until this point.
func (m *hgDataMigration) removeSources() error {
	var errs []error
	for _, path := range m.sources {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// changeHGDataDir moves every Hongguo cache file to target: flush pending
// state, stop the discover-snapshot writers, stage and verify each file,
// commit settings atomically, then remove the old files. Any failure rolls
// back the copies and leaves both the old files and the old setting as they
// were.
func (a *app) changeHGDataDir(raw string) {
	target := strings.TrimSpace(raw)
	if target == "" {
		a.toast = "没有选择文件夹"
		return
	}
	if abs, err := filepath.Abs(target); err == nil {
		target = abs
	}
	target = filepath.Clean(target)
	if a.settingsFile == "" {
		a.toast = "设置文件不可用，无法更改红果缓存位置"
		return
	}

	profileDir, cacheDir := a.hgDir(), a.hgCacheDir()
	if sameHGPath(target, profileDir) && sameHGPath(target, cacheDir) {
		a.toast = "红果本地缓存已经在这个文件夹"
		return
	}

	// Checkpoint what only lives in memory before copying. The history store
	// may have an asynchronous save in flight; Flush waits for it.
	if a.hg != nil {
		if a.hg.hist != nil {
			_ = a.hg.hist.Flush()
		}
		if a.hg.res != nil {
			_ = a.hg.res.Flush()
		}
	}

	// Hold the write side while the directory changes. Every discover
	// snapshot writer takes the read side and resolves its path under it, so
	// none can land in the old folder after the switch.
	hgCacheWriteMu.Lock()
	defer hgCacheWriteMu.Unlock()

	mig, err := a.migrateHGDataFiles(target, profileDir, cacheDir)
	if err != nil {
		a.toast = "迁移失败，旧缓存未动：" + err.Error()
		return
	}

	oldSaved := a.saved
	s := a.current()
	s.HGDataDir = target
	if err := a.writeSettingsValue(s); err != nil {
		a.saved = oldSaved
		mig.rollback()
		a.toast = "迁移失败，设置没有写成功，旧缓存未动：" + err.Error()
		return
	}
	// Commit the path before the lock is released so writers that waited
	// resolve the new folder.
	a.setHGConfiguredDataDir(target)
	a.saved = s
	a.rebuildHGStores()

	moved := mig.copied + mig.reused
	if err := mig.removeSources(); err != nil {
		a.toast = fmt.Sprintf("红果本地缓存已迁移到 %s（%d 个文件），但旧文件没删掉：%v", target, moved, err)
		return
	}
	a.toast = fmt.Sprintf("红果本地缓存已迁移到 %s（%d 个文件）", target, moved)
}

// migrateHGDataFiles copies every Hongguo cache file from profileDir and
// cacheDir into target, checking size and SHA-256 on both sides. Files are
// staged inside target first; the old files are only listed for deletion, not
// removed here.
func (a *app) migrateHGDataFiles(target, profileDir, cacheDir string) (*hgDataMigration, error) {
	mig := &hgDataMigration{target: target}
	info, err := os.Stat(target)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(target, 0o755); err != nil {
			return nil, err
		}
		mig.newDir = true
	case err != nil:
		return nil, err
	case !info.IsDir():
		return nil, fmt.Errorf("目标不是文件夹：%s", target)
	}

	files, err := a.hgDataFiles(profileDir, cacheDir)
	if err != nil {
		mig.rollback()
		return nil, err
	}

	staging, err := os.MkdirTemp(target, ".hg-migrate-")
	if err != nil {
		mig.rollback()
		return nil, err
	}
	mig.staging = staging

	// Stage and verify every copy before touching a single final name.
	type staged struct{ src, dst, temp string }
	var pending []staged
	seen := map[string]string{}
	for _, src := range files {
		name := filepath.Base(src)
		dst := filepath.Join(target, name)
		if sameHGPath(src, dst) {
			continue // already in the folder chosen
		}
		if prev, ok := seen[name]; ok && !sameHGPath(prev, src) {
			mig.rollback()
			return nil, fmt.Errorf("两个源目录都有 %s，无法确定迁移哪一个", name)
		}
		seen[name] = src
		mig.sources = append(mig.sources, src)

		if info, err := os.Stat(dst); err == nil {
			if info.IsDir() {
				mig.rollback()
				return nil, fmt.Errorf("目标目录已有同名文件夹：%s", name)
			}
			if err := sameHGFileContent(src, dst); err != nil {
				mig.rollback()
				return nil, fmt.Errorf("目标目录已有不同的同名文件：%s", name)
			}
			mig.reused++
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			mig.rollback()
			return nil, err
		}

		temp := filepath.Join(staging, name)
		if err := copyHGFileVerified(src, temp); err != nil {
			mig.rollback()
			return nil, fmt.Errorf("复制 %s：%w", name, err)
		}
		pending = append(pending, staged{src: src, dst: dst, temp: temp})
	}

	for _, p := range pending {
		if err := os.Rename(p.temp, p.dst); err != nil {
			mig.rollback()
			return nil, fmt.Errorf("放入 %s：%w", filepath.Base(p.dst), err)
		}
		mig.placed = append(mig.placed, p.dst)
		if err := sameHGFileContent(p.src, p.dst); err != nil {
			mig.rollback()
			return nil, fmt.Errorf("核对 %s：%w", filepath.Base(p.dst), err)
		}
		mig.copied++
	}
	_ = os.Remove(staging)
	mig.staging = ""
	return mig, nil
}

// hgDataFiles lists the files that belong to 红果 in the two source folders.
// hongguo-* and hg-* cover the seven profile files, the three discover
// snapshots, and any restore/queue file a later change persists there; temp
// files are dot-prefixed and skipped.
func (a *app) hgDataFiles(profileDir, cacheDir string) ([]string, error) {
	var files []string
	seen := map[string]bool{}
	add := func(dir string) error {
		if dir == "" {
			return nil
		}
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() || !hgCacheFileName(e.Name()) {
				continue
			}
			path := filepath.Join(dir, e.Name())
			if !seen[path] {
				seen[path] = true
				files = append(files, path)
			}
		}
		return nil
	}
	if err := add(profileDir); err != nil {
		return nil, err
	}
	if !sameHGPath(profileDir, cacheDir) {
		if err := add(cacheDir); err != nil {
			return nil, err
		}
	}
	slices.Sort(files)
	return files, nil
}

func hgCacheFileName(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") {
		return false
	}
	lower := strings.ToLower(name)
	if !strings.HasSuffix(lower, ".json") {
		return false
	}
	if strings.HasPrefix(lower, "hongguo-") || strings.HasPrefix(lower, "hg-") {
		return true
	}
	// The recommendation restore queue's file name is decided by the change
	// that adds it; accept the likely spellings without naming a file that
	// does not exist today.
	return strings.Contains(lower, "restore") || strings.Contains(lower, "feed") || strings.Contains(lower, "queue")
}

// copyHGFileVerified copies src to dst and verifies the written file's size
// and SHA-256 against the source.
func copyHGFileVerified(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	written, werr := io.Copy(out, in)
	cerr := out.Close()
	if werr != nil {
		return werr
	}
	if cerr != nil {
		return cerr
	}
	if written != info.Size() {
		return fmt.Errorf("大小不一致（源 %d，写 %d）", info.Size(), written)
	}
	return sameHGFileContent(src, dst)
}

// sameHGFileContent reports whether two files have the same size and SHA-256.
func sameHGFileContent(aPath, bPath string) error {
	aInfo, err := os.Stat(aPath)
	if err != nil {
		return err
	}
	bInfo, err := os.Stat(bPath)
	if err != nil {
		return err
	}
	if aInfo.Size() != bInfo.Size() {
		return fmt.Errorf("大小不一致（%d / %d）", aInfo.Size(), bInfo.Size())
	}
	aSum, err := hgFileSHA256(aPath)
	if err != nil {
		return err
	}
	bSum, err := hgFileSHA256(bPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(aSum, bSum) {
		return errors.New("SHA-256 不一致")
	}
	return nil
}

func hgFileSHA256(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

func sameHGPath(aPath, bPath string) bool {
	if aPath == "" || bPath == "" {
		return false
	}
	if abs, err := filepath.Abs(aPath); err == nil {
		aPath = abs
	}
	if abs, err := filepath.Abs(bPath); err == nil {
		bPath = abs
	}
	aPath, bPath = filepath.Clean(aPath), filepath.Clean(bPath)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(aPath, bPath)
	}
	return aPath == bPath
}

// rebuildHGStores points the running Hongguo state at the new folder: the
// service is reconfigured, history and reservations are reopened, and the
// account service is rebuilt so its session and device paths follow.
func (a *app) rebuildHGStores() {
	h := a.hg
	if h == nil {
		return
	}
	h.trackRev++
	h.resRev++
	cfg := a.hgConfig()
	if h.svc != nil {
		if err := h.svc.Reconfigure(cfg); err != nil {
			h.err = err.Error()
			a.toast = "红果缓存已迁移，但服务重新应用配置失败：" + err.Error()
		} else {
			h.cfg, h.err = cfg, ""
		}
	}
	histPath := ""
	if dir := a.hgDir(); dir != "" {
		histPath = filepath.Join(dir, "hongguo-history.json")
	}
	hist, err := hg.NewHistoryStore(histPath)
	if err != nil {
		h.err = err.Error()
		hist, _ = hg.NewHistoryStore("")
	}
	h.hist = hist
	resPath := ""
	if dir := a.hgDir(); dir != "" {
		resPath = filepath.Join(dir, hgReservationsFile)
	}
	res, err := hg.NewReservationStore(resPath)
	if err != nil {
		h.err = err.Error()
		res, _ = hg.NewReservationStore("")
	}
	h.res = res
	// NewAccountService fixes the session and device paths when it is built,
	// so drop it and restore the session from the new folder.
	h.auth = hgAuth{}
	a.hgCheckAuth()
}
