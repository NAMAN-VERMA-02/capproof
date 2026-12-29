//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !windows

package main

import (
	"errors"
	"os"
)

func lockLedger(*os.File) error {
	return errors.New("exclusive ledger locking unavailable on this platform")
}
