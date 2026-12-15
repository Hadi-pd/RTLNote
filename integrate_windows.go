//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
)

const createNoWindow = 0x08000000 // reg.exe must not flash a console window

func runReg(mode string, args ...string) error {
	cmd := exec.Command("reg", append([]string{mode}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("reg %s failed: %s", mode, strings.TrimSpace(string(out)))
	}
	return nil
}
