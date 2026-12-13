// Command spin is a runaway build: one goroutine loops forever. As a
// safety net for a broken limiter it gives up after 30 s of wall time.
package main

import (
	"fmt"
	"os"
	"time"
)

func main() {
	fmt.Println("spinning")
	stop := time.Now().Add(30 * time.Second)
	x := uint64(1)
	for i := 0; ; i++ {
		x = x*6364136223846793005 + 1442695040888963407
		if i&(1<<20-1) == 0 && time.Now().After(stop) {
			fmt.Println("spin: not killed within 30 s", x)
			os.Exit(3)
		}
	}
}
