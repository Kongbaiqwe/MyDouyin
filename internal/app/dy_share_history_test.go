package app

import (
	"os"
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
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`[{"id":"untouched-a","at":"2026-12-02T12:00:00Z"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	history := loadShareHistory(file)
	for _, event := range []shareEvent{
		{ID: "frequent", At: now.Add(-14 * day)}, {ID: "frequent", At: now.Add(-14 * day)},
		{ID: "frequent", At: now.Add(-14 * day)}, {ID: "recent", At: now},
		{ID: "older", At: now.Add(-30 * day)}, {ID: "expired", At: now.Add(-91 * day)},
	} {
		if err := history.record(shareKey{sender: "a", recipient: event.ID}, event.At); err != nil {
			t.Fatal(err)
		}
	}
	original := []dy.Sharee{{ID: "untouched-b"}, {ID: "expired"}, {ID: "older"}, {ID: "recent"}, {ID: "untouched-a"}, {ID: "frequent"}}
	reloaded := loadShareHistory(file)
	if !slices.Equal(reloaded.events, history.events) {
		t.Fatalf("reloaded events: %v, want %v", reloaded.events, history.events)
	}
	var got []string
	for _, user := range reloaded.rank("a", original, now) {
		got = append(got, user.ID)
	}
	want := []string{"frequent", "recent", "older", "untouched-b", "expired", "untouched-a"}
	if !slices.Equal(got, want) || original[0].ID != "untouched-b" {
		t.Fatalf("ranked %v, want %v, original %v", got, want, original)
	}
	if ranked := reloaded.rank("b", original, now); !slices.Equal(ranked, original) {
		t.Fatalf("a's history influenced b's original ordering: %v", ranked)
	}
}

func TestShareSuccessSurvivesSessionReset(t *testing.T) {
	file := filepath.Join(t.TempDir(), "dy-share-history.json")
	a := &app{signedIn: true, me: dy.User{ID: "a"}, posted: make(chan func(), 2), shareHistory: loadShareHistory(file)}
	v, u := dy.Video{ID: "video"}, dy.Sharee{ID: "recipient"}
	started := make(chan struct{}, 2)
	a.sendShare = func(dy.Video, dy.Sharee) error { started <- struct{}{}; return nil }
	a.shareTo(v, u)
	select {
	case apply := <-a.posted:
		a.resetShareFriends()
		a.me = dy.User{ID: "b"}
		apply()
	case <-time.After(2 * time.Second):
		t.Fatal("successful send did not post a completion")
	}
	history := loadShareHistory(file)
	key := shareKey{sender: "a", video: v.ID, recipient: u.ID}
	if a.sharePending[key] || !a.shareHistory.sent[key] || !history.sent[key] || history.sent[shareKey{sender: "b", video: v.ID, recipient: u.ID}] {
		t.Fatalf("success was not persisted for the sender: %+v", history.events)
	}
	a.me = dy.User{ID: "a"}
	a.shareTo(v, u)
	if a.sharePending[key] || len(started) != 1 {
		t.Fatal("the original sender could share the same video to the same recipient again")
	}
}
