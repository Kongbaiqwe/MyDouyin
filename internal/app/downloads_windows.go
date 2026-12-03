package app

import "golang.org/x/sys/windows"

// downloadsDir is the user's 下载 folder: where Windows keeps it, which
// its properties' 位置 tab may have moved off %USERPROFILE% (#57). A
// variable, for tests to keep off the real one.
var downloadsDir = func() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
}
