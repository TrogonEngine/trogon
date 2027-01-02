//go:build !unix

package core_test

// blockInSyscall blocks the calling goroutine for good in a way no context
// reaches. Off Unix it waits on a channel nobody sends to.
func blockInSyscall() {
	<-make(chan struct{})
}
