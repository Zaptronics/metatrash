//go:build !windows

package service

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// ownProgramRunning reports whether pid is a running process of this program.
// On Linux it compares the process's executable with ours (a reboot or a long
// uptime hands old pids to other programs); elsewhere a live pid counts.
func ownProgramRunning(pid int) bool {
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return false
	}
	target, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		if _, statErr := os.Stat("/proc/self/exe"); statErr == nil && !errors.Is(err, os.ErrPermission) {
			return false // Linux, and the process is gone
		}
		return true // not Linux, or not allowed to look: assume it's ours
	}
	self, err := os.Executable()
	if err != nil {
		return true
	}
	clean := func(p string) string { return filepath.Base(strings.TrimSuffix(p, " (deleted)")) }
	return clean(target) == clean(self)
}
