//go:build !linux

package agent

func checkDiskSpace(_ string, _ uint64) error {
	return nil
}
