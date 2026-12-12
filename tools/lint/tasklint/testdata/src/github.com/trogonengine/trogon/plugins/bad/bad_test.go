package bad

import "testing"

func TestGoroutine(t *testing.T) {
	done := make(chan struct{})
	go func() { close(done) }() // test files are not checked
	<-done
}
