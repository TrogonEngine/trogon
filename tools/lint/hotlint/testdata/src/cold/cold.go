// Package cold is not marked hot, so nothing here is reported.
package cold

import "fmt"

func f(m map[int]int) any {
	for range m {
		defer fmt.Println()
	}
	return m[0]
}
