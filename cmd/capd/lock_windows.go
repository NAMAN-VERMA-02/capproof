package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// Windows permits locking beyond EOF. Reserve one byte far beyond SQLite's
// data and locking region, released when the process closes the handle.
func lockLedger(file *os.File) error {
	offset := windows.Overlapped{OffsetHigh: 0x7fffffff}
	return windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &offset)
}
