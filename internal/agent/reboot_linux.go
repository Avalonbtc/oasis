//go:build linux

package agent

import "os/exec"

func rebootHost() {
	_ = exec.Command("systemctl", "reboot").Run()
}
