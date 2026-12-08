//go:build unix && !linux

package runtime_test

import "syscall"

func getsid(pid int) (int, error) {
	return syscall.Getsid(pid)
}
