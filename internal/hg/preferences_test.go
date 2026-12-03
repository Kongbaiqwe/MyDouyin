package hg

import (
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/testutil"
)

func TestFeedLearningClearPreservesPreferencesAndProgress(t *testing.T) {
	dir := testutil.PersistentTempDir(t)
	prefs, err := ReadFeedPreferences(dir)
	if err != nil || prefs.Strength != "light" || prefs.Bias != "balanced" || !prefs.AutoPlay || prefs.RecommendOff {
		t.Fatalf("defaults: %+v, error %v", prefs, err)
	}
	prefs.Liked, prefs.AutoPlay = []string{"悬疑"}, false
	prefs.RecommendOff = true
	if err := WriteFeedPreferences(dir, prefs); err != nil {
		t.Fatal(err)
	}
	history, err := NewHistoryStore(filepath.Join(dir, "hongguo-history.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := history.RecordProgress(Series{ID: "drama"}, Episode{ID: "episode", Index: 1}, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := WriteFeedLearning(dir, FeedLearning{Skips: []FeedSkip{{SeriesID: "drama"}}}); err != nil {
		t.Fatal(err)
	}
	if err := ClearFeedLearning(dir); err != nil {
		t.Fatal(err)
	}
	learning, err := ReadFeedLearning(dir)
	if err != nil || len(learning.Skips) != 0 || learning.ClearedAt.IsZero() {
		t.Fatalf("clear failed: %+v, error %v", learning, err)
	}
	updated, err := ReadFeedPreferences(dir)
	if err != nil || len(updated.Liked) != 1 || updated.Liked[0] != "悬疑" || updated.AutoPlay || !updated.RecommendOff {
		t.Fatalf("preferences changed: %+v, error %v", updated, err)
	}
	history, err = NewHistoryStore(filepath.Join(dir, "hongguo-history.json"))
	if err != nil {
		t.Fatal(err)
	}
	if entry, ok := history.Get("drama"); !ok || entry.Position != 4*time.Second {
		t.Fatalf("progress changed: %+v", entry)
	}
}
