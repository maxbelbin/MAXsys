//go:build !windows

package mods

import (
	"fmt"
	"os"
	"syscall"
)

func isLink(info os.FileInfo) bool {
	return info.Mode()&os.ModeSymlink != 0
}

func lockFile(file *os.File) error {
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("the profile is in use by another MAXsys window: %w", err)
	}
	return nil
}
