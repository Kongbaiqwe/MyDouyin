package app

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/testutil"
)

func BenchmarkHGFeedRank(b *testing.B) {
	for _, disliked := range []bool{false, true} {
		b.Run("disliked="+strconv.FormatBool(disliked), func(b *testing.B) {
			signals := hgFeedSignalSnapshot{
				prefs: hg.FeedPreferences{Liked: []string{"悬疑", "都市"}, Strength: "strong"},
			}
			if disliked {
				signals.prefs.Disliked = []string{"古装", "家庭"}
			}
			page := make([]hg.Series, 30)
			categories := []string{"甜宠", "悬疑", "都市", "古装"}
			for index := range page {
				page[index] = hg.Series{ID: strconv.Itoa(index), Category: categories[index%len(categories)], Tags: []string{"重生", " 甜宠 ", "穿越"}}
			}
			items := make([]hg.Series, len(page))
			reasons := make(map[string]string, len(page))
			b.ReportAllocs()
			for b.Loop() {
				copy(items, page)
				signals.rank(items, 0, reasons)
			}
		})
	}
}

func TestHGLearnedGenresUseFeedLearning(t *testing.T) {
	signals := hgFeedSignalSnapshot{
		prefs:   hg.FeedPreferences{Liked: []string{"穿越"}},
		weights: map[string]int{"favorite": 3, "watched": 1, "unknown": 1},
		metadata: map[string]hg.Series{
			"favorite": {Category: "悬疑", Tags: []string{"悬疑", "都市"}},
			"watched":  {Category: "悬疑", Tags: []string{"甜宠"}},
		},
		skips: []hg.FeedSkip{{Labels: []string{"悬疑", "甜宠", "古装"}}},
	}
	want := []hg.LearnedGenre{
		{Name: "悬疑", Weight: 1, Count: 2},
		{Name: "都市", Weight: 1, Count: 1},
		{Name: "甜宠", Weight: 0, Count: 1},
	}
	if got := signals.learnedGenres(); !slices.Equal(got, want) {
		t.Fatalf("learned genres = %+v, want %+v", got, want)
	}
}

func TestHGLearnedGenresPersistAcrossRestart(t *testing.T) {
	dir := testutil.PersistentTempDir(t)
	path := filepath.Join(dir, "hongguo-history.json")
	store, err := hg.NewHistoryStore(path)
	if err != nil {
		t.Fatal(err)
	}
	watched := hg.Series{ID: "watched", Category: "Mystery", Tags: []string{" Mystery ", "Drama"}}
	for _, series := range []hg.Series{watched, {ID: watched.ID}, {ID: "untagged"}} {
		if err := store.RecordProgress(series, hg.Episode{ID: "ep-1"}, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.ToggleFavorite(hg.Series{ID: "favorite", Category: "Comedy"}); err != nil {
		t.Fatal(err)
	}
	writer := &app{settingsFile: filepath.Join(dir, "settings.json")}
	writer.hgNoteFeedSkip(hg.Series{ID: "skipped", Tags: []string{" Mystery ", "MYSTERY"}})
	reader := &app{settingsFile: writer.settingsFile, hg: &hgApp{}}
	reader.hg.hist, err = hg.NewHistoryStore(path)
	if err != nil {
		t.Fatal(err)
	}
	signals := reader.hgFeedSignals()
	want := []hg.LearnedGenre{
		{Name: "comedy", Count: 1, Weight: 1},
		{Name: "drama", Count: 1, Weight: 1.0 / 3},
		{Name: "mystery", Count: 1, Weight: 0},
	}
	if got := signals.learnedGenres(); !slices.Equal(got, want) {
		t.Fatalf("learned genres after restart = %+v, want %+v", got, want)
	}
	if len(signals.skips) != 1 || !slices.Equal(signals.skips[0].Labels, []string{"mystery"}) ||
		!slices.Equal(signals.skips[0].Tags, []string{" Mystery ", "MYSTERY"}) {
		t.Fatalf("saved skips = %+v", signals.skips)
	}
}

func TestHGRecommendOffDisablesPersonalization(t *testing.T) {
	signals := hgFeedSignalSnapshot{
		prefs:   hg.FeedPreferences{RecommendOff: true, Strength: "strong", Bias: "popular", Liked: []string{"悬疑"}, BlockedSeries: []string{"blocked"}},
		popular: map[string]int{"favorite": 1},
	}
	items := []hg.Series{{ID: "first"}, {ID: "favorite", Category: "悬疑"}}
	reasons := map[string]string{"favorite": "previous reason"}
	signals.enrich(context.Background(), nil, items)
	signals.rank(items, 0, reasons)
	if items[0].ID != "first" || len(reasons) != 0 || !signals.blocked(hg.Series{ID: "blocked"}) {
		t.Fatalf("items = %+v, reasons = %v", items, reasons)
	}
}
