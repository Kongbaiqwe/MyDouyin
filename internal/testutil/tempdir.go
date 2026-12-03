package testutil

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func PersistentTempDir(t testing.TB) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		return t.TempDir()
	}
	dir, err := os.MkdirTemp(t.TempDir(), "persistent-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := RemovePersistentDir(dir, t.Name(), t.Logf); err != nil {
			t.Error(err)
		}
	})
	return dir
}

func RemovePersistentDir(dir, name string, logf func(string, ...any)) error {
	first := os.RemoveAll(dir)
	if first == nil {
		return nil
	}
	const errorDirNotEmpty = syscall.Errno(145)
	err := first
	retries := 0
	if runtime.GOOS == "windows" {
		for delay := 5 * time.Millisecond; delay <= 320*time.Millisecond && errors.Is(err, errorDirNotEmpty); delay *= 2 {
			time.Sleep(delay)
			retries++
			err = os.RemoveAll(dir)
		}
	}
	if err != nil {
		return fmt.Errorf("persistent fixture cleanup failed: test=%s initial error=%v retries=%d final error=%w", name, first, retries, err)
	}
	logf("已知 Windows 清理间歇（已恢复）: test=%s initial error=%v retries=%d final=removed", name, first, retries)
	return nil
}
