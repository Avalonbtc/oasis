//go:build linux

package agent

import (
	"fmt"
	"syscall"
)

// checkDiskSpace verifies free space on dir is at least requiredBytes.
func checkDiskSpace(dir string, requiredBytes uint64) error {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return fmt.Errorf("statfs %s: %w", dir, err)
	}
	avail := st.Bavail * uint64(st.Bsize)
	if avail < requiredBytes {
		return fmt.Errorf("insufficient disk space in %s: available %d bytes, need %d bytes", dir, avail, requiredBytes)
	}
	return nil
}
