package tiktok

import (
	"fmt"
	"os"
	"testing"

	"douyin/internal/testutil"
)

// TestMain points the config directory, where TikTok/cookies.json is kept, at
// a temporary one: the tests save cookies and log out, which on the real one
// would overwrite the user's TikTok login and then delete it.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tiktok-test-")
	if err != nil {
		panic(err)
	}
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA"} {
		os.Setenv(k, dir)
	}
	code := m.Run()
	if err := testutil.RemovePersistentDir(dir, "TestMain", func(format string, args ...any) {
		fmt.Fprintf(os.Stderr, format+"\n", args...)
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}
