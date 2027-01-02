// Command hog is a runaway build: it allocates without bound, touching
// every page so the memory is resident. As a safety net for a broken
// limiter it stops at 2 GiB.
package main

import (
	"fmt"
	"os"
)

func main() {
	const chunk = 1 << 20
	var keep [][]byte
	for len(keep) < 2<<30/chunk {
		b := make([]byte, chunk)
		for i := 0; i < len(b); i += 4096 {
			b[i] = 1
		}
		keep = append(keep, b)
	}
	fmt.Println("hog: not killed by 2 GiB")
	os.Exit(3)
}
