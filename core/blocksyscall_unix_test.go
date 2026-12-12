//go:build unix

package core_test

import "syscall"

// blockInSyscall blocks the calling goroutine in the kernel for good: a
// read from a pipe nobody writes to, the way a goroutine stuck in a driver
// or FFI call is. Cancelling a context cannot reach it.
func blockInSyscall() {
	var fds [2]int
	if err := syscall.Pipe(fds[:]); err != nil {
		panic(err)
	}
	var b [1]byte
	_, _ = syscall.Read(fds[0], b[:])
}
