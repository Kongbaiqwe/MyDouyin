package testutil

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func PersistentTempDir(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		return t.TempDir()
	}
	const errorDirNotEmpty = syscall.Errno(145)
	dir, err := os.MkdirTemp(t.TempDir(), "persistent-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		first := os.RemoveAll(dir)
		if first == nil {
			return
		}
		err := first
		for delay := 5 * time.Millisecond; delay <= 320*time.Millisecond && errors.Is(err, errorDirNotEmpty); delay *= 2 {
			time.Sleep(delay)
			err = os.RemoveAll(dir)
		}
		switch {
		case err != nil:
			t.Errorf("persistent fixture cleanup failed: initial error: %v; final error: %v", first, err)
		case t.Failed():
			t.Errorf("persistent fixture cleanup recovered after retry: %v", first)
		default:
			t.Errorf("known Windows cleanup race: assertions passed and deletion recovered after retry: %v", first)
		}
	})
	return dir
}
