package simpkg

import (
	"testing"
	"time"
)

// Test files are not simulation code.
func TestClock(t *testing.T) {
	_ = time.Now()
	ch := make(chan int, 1)
	ch <- 1
}
