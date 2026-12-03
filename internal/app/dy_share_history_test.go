package app

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/testutil"
)

func TestShareHistoryRanking(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	const day = 24 * time.Hour
	file := filepath.Join(testutil.PersistentTempDir(t), "Douyin", "dy-share-history.json")
	history := loadShareHistory(file)
	for _, event := range []shareEvent{
		{ID: "frequent", At: now.Add(-14 * day)}, {ID: "frequent", At: now.Add(-14 * day)},
		{ID: "frequent", At: now.Add(-14 * day)}, {ID: "recent", At: now},
		{ID: "older", At: now.Add(-30 * day)}, {ID: "expired", At: now.Add(-91 * day)},
	} {
		if err := history.record(event.ID, event.At); err != nil {
			t.Fatal(err)
		}
	}
	original := []dy.User{{ID: "untouched-b"}, {ID: "expired"}, {ID: "older"}, {ID: "recent"}, {ID: "untouched-a"}, {ID: "frequent"}}
	reloaded := loadShareHistory(file)
	if !slices.Equal(reloaded.events, history.events) {
		t.Fatalf("reloaded events: %v, want %v", reloaded.events, history.events)
	}
	var got []string
	for _, user := range reloaded.rank(original, now) {
		got = append(got, user.ID)
	}
	want := []string{"frequent", "recent", "older", "untouched-b", "expired", "untouched-a"}
	if !slices.Equal(got, want) || original[0].ID != "untouched-b" {
		t.Fatalf("ranked %v, want %v, original %v", got, want, original)
	}
}
