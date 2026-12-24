//go:build !linux

package agent

import (
	"os"
	"runtime"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

type stubSysCollector struct {
	bootID string
}

func newSysCollector() SysCollector {
	return &stubSysCollector{bootID: "non-linux-boot"}
}

func (c *stubSysCollector) BootID() string     { return c.bootID }
func (c *stubSysCollector) UptimeSec() float64 { return 0 }

func (c *stubSysCollector) Hardware() *protocol.HardwareInfo {
	host, _ := os.Hostname()
	return &protocol.HardwareInfo{
		Hostname: host,
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		CPU:      &protocol.CPUInfo{LogicalCPUs: runtime.NumCPU()},
	}
}

func processPGID(_ int) int { return 0 }

func (c *stubSysCollector) Collect() protocol.SystemMetrics {
	return protocol.SystemMetrics{
		LogicalCPUs: runtime.NumCPU(),
	}
}
