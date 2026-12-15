//go:build !windows

package main

import "fmt"

// Never reached: integrateAdd/integrateRemove gate on windowsOnly() first.
func runReg(mode string, args ...string) error {
	return fmt.Errorf("reg is only available on Windows")
}
