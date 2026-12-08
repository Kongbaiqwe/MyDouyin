package app

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"sync"
	"testing"
	"time"

	"douyin/internal/fq"
)

// fakeDAV is a WebDAV server with one account: folders and files in memory.
type fakeDAV struct {
	mu      sync.Mutex
	dirs    map[string]bool
	files   map[string][]byte
	methods []string
}

func (f *fakeDAV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, p, ok := r.BasicAuth(); !ok || u != "me" || p != "dav-pass" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.methods = append(f.methods, r.Method+" "+r.URL.Path)
	switch r.Method {
	case "PROPFIND":
		if !f.dirs[r.URL.Path] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
	case "MKCOL":
		if f.dirs[r.URL.Path] {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.dirs[r.URL.Path] = true
		w.WriteHeader(http.StatusCreated)
	case http.MethodPut:
		if !f.dirs[path.Dir(r.URL.Path)+"/"] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.files[r.URL.Path], _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
	case http.MethodGet:
		b, ok := f.files[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write(b)
	case http.MethodDelete:
		delete(f.files, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func TestWebDAVFanqieBackupRestoreMergeAnd404Compat(t *testing.T) {
	t.Parallel()
	dav := &fakeDAV{dirs: map[string]bool{"/dav/": true}, files: map[string][]byte{}}
	srv := httptest.NewServer(dav)
	defer srv.Close()
	ctx := context.Background()

	// 1. Machine without MyFanqie files uploads only settings and never initializes ensureFQ.
	plain := settingsApp(t, `{"autoNext":true}`)
	initCalls := 0
	plain.newFQService = func(cfg fq.Config) (*fq.Service, error) {
		initCalls++
		return newOfflineFQService(cfg)
	}
	plain.backup.dav = webdavConfig{URL: srv.URL + "/dav/MyDouyin", User: "me", Password: "dav-pass"}
	d := davClient{cfg: plain.backup.dav, http: srv.Client()}

	plainBundle, err := plain.webdavBackupBundle(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(plainBundle.fqShelf) != 0 || len(plainBundle.fqSources) != 0 || plain.fq != nil || initCalls != 0 {
		t.Fatalf("expected no MyFanqie payloads or ensureFQ call: shelf=%d sources=%d fq=%v calls=%d",
			len(plainBundle.fqShelf), len(plainBundle.fqSources), plain.fq != nil, initCalls)
	}
	if err := d.uploadBundle(ctx, plainBundle); err != nil {
		t.Fatal(err)
	}
	dav.mu.Lock()
	if len(dav.files) != 1 {
		t.Fatalf("expected only settings file uploaded, got %v", slices.Collect(maps.Keys(dav.files)))
	}
	dav.mu.Unlock()

	// 2. Older settings-only backup (404 on sibling files) restores cleanly with sync enabled.
	compat := settingsApp(t, `{"autoNext":false}`)
	compat.newFQService = func(cfg fq.Config) (*fq.Service, error) {
		t.Fatal("restore must not call ensureFQ passively")
		return nil, nil
	}
	gotOld, err := d.downloadBundle(ctx, true)
	if err != nil {
		t.Fatalf("download old settings-only backup: %v", err)
	}
	if len(gotOld.fqShelf) != 0 || len(gotOld.fqSources) != 0 {
		t.Fatalf("expected nil siblings on 404, got shelf=%d sources=%d", len(gotOld.fqShelf), len(gotOld.fqSources))
	}
	if _, hasFQ, err := compat.restoreWebDAVBundle(gotOld); err != nil || hasFQ || !compat.autoNext {
		t.Fatalf("restore old backup: hasFQ=%v autoNext=%v err=%v", hasFQ, compat.autoNext, err)
	}

	// 3. Machine with fanqie-shelf.json and fanqie-sources.json on disk uploads siblings without ensureFQ.
	tOld := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	tNew := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	from := settingsApp(t, `{"autoNext":true,"volume":0.6}`)
	from.newFQService = func(cfg fq.Config) (*fq.Service, error) {
		t.Fatal("upload must not call ensureFQ passively")
		return nil, nil
	}
	from.backup.dav = plain.backup.dav
	fromStore, err := fq.NewStore(from.fqDir(), func() time.Time { return tNew })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fromStore.AddToShelf(fq.ShelfItem{BookID: "1001", Title: "云端书A", LastItemID: "ch20", LastOrder: 20, LastReadAt: tNew}); err != nil {
		t.Fatal(err)
	}
	if _, err := fromStore.AddBookmark(fq.Bookmark{ID: "bm_cloud", BookID: "1001", ItemID: "ch20", ParagraphIndex: 3, Snippet: "云端书签"}); err != nil {
		t.Fatal(err)
	}
	fromSources, err := fq.NewSourceStore(from.fqDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := fromSources.Upsert(fq.BookSource{ID: "src_cloud", Name: "云端源", BaseURL: "https://cloud.example.com", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	// Opt-out checkbox skips sibling files.
	from.backup.dav.SyncFanqieOff = true
	offBundle, err := from.webdavBackupBundle(tNew)
	if err != nil {
		t.Fatal(err)
	}
	if len(offBundle.fqShelf) != 0 || len(offBundle.fqSources) != 0 {
		t.Fatalf("SyncFanqieOff should omit sibling payloads")
	}

	from.backup.dav.SyncFanqieOff = false
	fullBundle, err := from.webdavBackupBundle(tNew)
	if err != nil {
		t.Fatal(err)
	}
	if len(fullBundle.fqShelf) == 0 || len(fullBundle.fqSources) == 0 || from.fq != nil {
		t.Fatalf("expected both sibling payloads without ensureFQ: shelf=%d sources=%d fq=%v",
			len(fullBundle.fqShelf), len(fullBundle.fqSources), from.fq != nil)
	}
	if err := d.uploadBundle(ctx, fullBundle); err != nil {
		t.Fatal(err)
	}
	dav.mu.Lock()
	for _, name := range []string{webdavBackupName, webdavFQShelfName, webdavFQSourcesName} {
		if _, ok := dav.files["/dav/MyDouyin/"+name]; !ok {
			t.Fatalf("missing uploaded file %s: %v", name, slices.Collect(maps.Keys(dav.files)))
		}
	}
	dav.mu.Unlock()

	// 4. Restore merges with existing local books, bookmarks, and sources (never wipes), keeping a.fq nil.
	to := settingsApp(t, `{"autoNext":false,"volume":1}`)
	to.newFQService = func(cfg fq.Config) (*fq.Service, error) {
		t.Fatal("restore must not call ensureFQ passively")
		return nil, nil
	}
	toStore, err := fq.NewStore(to.fqDir(), func() time.Time { return tOld })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := toStore.AddToShelf(fq.ShelfItem{BookID: "1001", Title: "云端书A", LastItemID: "ch5", LastOrder: 5, LastReadAt: tOld}); err != nil {
		t.Fatal(err)
	}
	if _, err := toStore.AddToShelf(fq.ShelfItem{BookID: "2002", Title: "本地书B"}); err != nil {
		t.Fatal(err)
	}
	if _, err := toStore.AddBookmark(fq.Bookmark{ID: "bm_local", BookID: "2002", ItemID: "ch1", ParagraphIndex: 1, Snippet: "本地书签"}); err != nil {
		t.Fatal(err)
	}
	toSources, err := fq.NewSourceStore(to.fqDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := toSources.Upsert(fq.BookSource{ID: "src_local", Name: "本地源", BaseURL: "https://local.example.com", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	dl, err := d.downloadBundle(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, hasFQ, err := to.restoreWebDAVBundle(dl); err != nil || !hasFQ || to.fq != nil {
		t.Fatalf("restore merge: hasFQ=%v fq=%v err=%v", hasFQ, to.fq != nil, err)
	}
	reloadedStore, err := fq.NewStore(to.fqDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if itA, ok := reloadedStore.GetShelfItem("", "1001"); !ok || itA.LastItemID != "ch20" {
		t.Fatalf("book 1001 should advance to newer cloud progress: ok=%v got=%+v", ok, itA)
	}
	if _, ok := reloadedStore.GetShelfItem("", "2002"); !ok {
		t.Fatal("existing local book 2002 was wiped during restore")
	}
	if bms := reloadedStore.ListBookmarks("", ""); len(bms) != 2 {
		t.Fatalf("expected 2 merged bookmarks, got %+v", bms)
	}
	reloadedSources, err := fq.NewSourceStore(to.fqDir())
	if err != nil {
		t.Fatal(err)
	}
	if srcs := reloadedSources.List(); len(srcs) != 2 {
		t.Fatalf("expected 2 merged sources, got %+v", srcs)
	}

	// 5. When a.fq is already initialized, restore updates svc and reloads local UI slices.
	live := settingsApp(t, `{"autoNext":false}`)
	live.newFQService = func(cfg fq.Config) (*fq.Service, error) {
		cfg.DisableOHG = true
		cfg.DisableAppChannel = true
		return fq.NewService(cfg)
	}
	f := live.ensureFQ()
	t.Cleanup(func() { _ = f.svc.Close() })
	if _, err := f.svc.AddToShelf(fq.ShelfItem{BookID: "3003", Title: "在线本地书"}); err != nil {
		t.Fatal(err)
	}
	f.reloadLocal()
	if _, hasFQ, err := live.restoreWebDAVBundle(dl); err != nil || !hasFQ {
		t.Fatalf("live restore: hasFQ=%v err=%v", hasFQ, err)
	}
	if len(f.shelf) != 2 || len(f.sources) != 1 || f.sources[0].ID != "src_cloud" {
		t.Fatalf("live reloadLocal mismatch: shelf=%+v sources=%+v", f.shelf, f.sources)
	}
}
