//go:build !windows

package app

import (
	"os"
	"path/filepath"
)

// downloadsDir is the user's Downloads folder. A variable, for tests to
// keep off the real one.
var downloadsDir = func() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Downloads"), err
}
