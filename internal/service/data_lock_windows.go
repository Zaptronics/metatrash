//go:build windows

package service

import "syscall"

// ownProgramRunning reports whether pid is a running process (Windows: any
// process; pids are rarely reused this soon).
func ownProgramRunning(pid int) bool {
	const queryLimitedInformation = 0x1000
	h, err := syscall.OpenProcess(queryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return true
	}
	const stillActive = 259
	return code == stillActive
}
