package hub

import (
	"path/filepath"
	"testing"
	"time"
)

func TestWatchSessionAfterForget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.json")
	log, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := log.Flush(); err != nil {
			t.Error(err)
		}
	})
	old := Item{Source: YouTube, ID: "video", WatchSession: log.NewWatchSession(), Progress: time.Second}
	log.Record(old)
	log.Forget(old.Source, old.ID)
	old.Progress = 20 * time.Second
	log.Record(old)
	if len(log.Recent(0)) != 0 {
		t.Fatal("late progress resurrected deleted watch")
	}
	fresh := old
	fresh.WatchSession = log.NewWatchSession()
	log.Record(fresh)
	if len(log.Recent(0)) != 1 {
		t.Fatal("new session did not restore watch")
	}
	log.Forget(fresh.Source, fresh.ID)
	log.Record(old)
	log.Record(fresh)
	if len(log.Recent(0)) != 0 {
		t.Fatal("previous sessions survived second deletion")
	}
	if err := log.Flush(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Flush() })
	if len(reopened.Recent(0)) != 0 {
		t.Fatal("deletion was not persisted")
	}
	fresh.WatchSession = reopened.NewWatchSession()
	reopened.Record(fresh)
	if len(reopened.Recent(0)) != 1 {
		t.Fatal("new process session could not record watch")
	}
}
