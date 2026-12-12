package hot

import (
	"fmt"
	"testing"
)

// Test files are not checked.
func TestPrint(t *testing.T) {
	m := map[int]int{1: 1}
	fmt.Println(m[1])
}
