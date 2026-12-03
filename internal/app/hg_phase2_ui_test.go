package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/testutil"
)

func TestHGRecommendationRootDoesNotExposeSearchOrOrbit(t *testing.T) {
	svc := &stubHGService{}
	a, tt := newHGTestApp(t, svc)
	a.switchMode(modeHongguo)
	if a.hg.root != hgRootDiscover || a.hg.top() != nil {
		t.Fatal("mode switch should select recommendation without preempting a deep link")
	}
	tt.Frame()
	if a.hgActiveFeed() == nil || !tt.HasText("猜你喜欢") || a.hgSearchAvailable() {
		t.Fatalf("expected a recommendation stage without search: %q", tt.Texts())
	}
	for _, label := range []string{"搜索", "搜索按钮", "引力场"} {
		if _, visible := tt.Find(label); visible {
			t.Fatalf("recommendation shows retired or unrelated control %q", label)
		}
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if a.hg.findFocus || a.hg.hotAttempted {
		t.Fatal("recommendation accepted Find-only shortcut/hot search")
	}
	a.hgSelectRoot(hgRootOrbit)
	if a.hg.root != hgRootDiscover || a.hgActiveFeed() == nil {
		t.Fatal("retired Orbit is still a valid navigation destination")
	}
	if err := tt.Click("找剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, visible := tt.Find("搜索"); !visible || a.hgActiveFeed() != nil {
		t.Fatalf("Find did not replace recommendation with its search field: %q", tt.Texts())
	}
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("追剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, visible := tt.Find("搜索"); visible || a.hgSearchAvailable() {
		t.Fatal("search must be absent from Track even after focusing in Find")
	}
	svc.mu.Lock()
	defer svc.mu.Unlock()
	for _, call := range svc.discoverCalls {
		if call != "推荐:" {
			t.Fatalf("an Orbit channel was started in the background: %v", svc.discoverCalls)
		}
	}
}

func TestHGRankBoardResetRejectsOldPage(t *testing.T) {
	oldStarted, unblockOld := make(chan string, 1), make(chan struct{})
	defer func() {
		if unblockOld != nil {
			close(unblockOld)
		}
	}()
	oldGate := unblockOld
	newCursor := make(chan string, 1)
	svc := &stubHGService{shortRankFn: func(_ context.Context, content, board, cursor string) (hg.ShortRankPage, error) {
		switch board {
		case "old":
			oldStarted <- cursor
			<-oldGate
			return hg.ShortRankPage{Board: "old", Items: []hg.RankItem{{SeriesID: "11"}}}, nil
		case "new":
			newCursor <- cursor
			return hg.ShortRankPage{Board: "new", Items: []hg.RankItem{{SeriesID: "22"}}}, nil
		}
		return hg.ShortRankPage{Board: "old", Cursor: "old-page-2", HasMore: true}, nil
	}}
	a, _ := newHGTestApp(t, svc)
	a.switchMode(modeHongguo)
	h := a.hg
	h.root, h.rankBoard, h.rankCursor, h.rankHasMore, h.rankLoaded = hgRootRank, "old", "old-page-2", true, true
	a.hgLoadRank(false)
	if cursor := <-oldStarted; cursor != "old-page-2" {
		t.Fatalf("old board cursor = %q", cursor)
	}
	a.hgSelectRankBoard("new")
	if cursor := <-newCursor; cursor != "" {
		t.Fatalf("new board used the old cursor %q", cursor)
	}
	(<-a.posted)()
	close(unblockOld)
	unblockOld = nil
	(<-a.posted)()
	if h.rankBoard != "new" || len(h.rankItems) != 1 || h.rankItems[0].SeriesID != "22" {
		t.Fatalf("stale rank page replaced new board: %s %+v", h.rankBoard, h.rankItems)
	}
}

func TestHGNewPicksFromBoundedReleasedCalendarDays(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC) // Dec 3 in UTC+8
	var calls []string
	svc := &stubHGService{newReleasesFn: func(_ context.Context, date, cursor string) (hg.NewReleasePage, error) {
		calls = append(calls, date+":"+cursor)
		if date == "" {
			return hg.NewReleasePage{Days: []hg.NewReleaseDay{
				{Date: "20261204"}, {Date: "20261203", Selected: true}, {Date: "20261202"},
				{Date: "20261202"}, {Date: "20261201"}, {Date: "20261130"}, {Date: "20261129"}, {Date: "20261121"},
			}, Items: []hg.Series{
				{ID: "1", ReleaseStatus: hg.ReleaseReleased}, {ID: "2", ReleaseStatus: hg.ReleaseUpcoming},
				{ID: "3", PublishAt: now}, {ID: "", ReleaseStatus: hg.ReleaseReleased},
			}, Cursor: "unused", HasMore: true}, nil
		}
		return hg.NewReleasePage{Items: []hg.Series{{ID: "1", ReleaseStatus: hg.ReleaseReleased}, {ID: date, ReleaseStatus: hg.ReleaseReleased}}}, nil
	}}
	got, err := hgCollectNewPicks(context.Background(), svc, now)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{":", "20261202:", "20261201:", "20261130:"}; !slices.Equal(calls, want) {
		t.Fatalf("requested dates %v, want %v", calls, want)
	}
	var ids []string
	for _, s := range got {
		ids = append(ids, s.ID)
	}
	if want := []string{"1", "20261202", "20261201", "20261130"}; !slices.Equal(ids, want) {
		t.Fatalf("picked IDs %v, want %v", ids, want)
	}
}

func TestWindowButtonsThemeFollowsSavedThemeAndImmersion(t *testing.T) {
	for _, tc := range []struct {
		saved     string
		immersive bool
		want      mygo.ThemeSource
	}{
		{"light", false, mygo.ThemeLight}, {"dark", false, mygo.ThemeDark},
		{"light", true, mygo.ThemeDark}, {"light", false, mygo.ThemeLight},
	} {
		file := filepath.Join(testutil.PersistentTempDir(t), "settings.json")
		if err := os.WriteFile(file, []byte(`{"theme":"`+tc.saved+`"}`), 0600); err != nil {
			t.Fatal(err)
		}
		a := &app{}
		a.loadSettings(file)
		if got := windowButtonsTheme(a.orbitIsDark(), tc.immersive); got != tc.want {
			t.Fatalf("saved %s, immersive %t: got %q, want %q", tc.saved, tc.immersive, got, tc.want)
		}
	}
}

func TestHGLocalBlockPersistsWithoutChangingWatchHistory(t *testing.T) {
	a, _ := newHGTestApp(t, &stubHGService{})
	a.switchMode(modeHongguo)
	if err := a.hg.hist.RecordProgress(hg.Series{ID: "1"}, hg.Episode{ID: "11"}, time.Second); err != nil {
		t.Fatal(err)
	}
	a.hgUISetBlockedSeries("1", true)
	p, err := hg.ReadFeedPreferences(a.hgDir())
	if err != nil || !slices.Equal(p.BlockedSeries, []string{"1"}) {
		t.Fatalf("blocked series not written locally: %+v %v", p, err)
	}
	if _, ok := a.hg.hist.Get("1"); !ok {
		t.Fatal("local block modified watch history")
	}
	a.hgUISetBlockedSeries("1", false)
	p, err = hg.ReadFeedPreferences(a.hgDir())
	if err != nil || len(p.BlockedSeries) != 0 {
		t.Fatalf("blocked series not cleared: %+v %v", p, err)
	}
}
