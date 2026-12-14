// Command game is a fake consumer's reference route: it prints what its
// engine and GPU modules do.
package main

import (
	"fmt"

	"example.com/eng"
	"example.com/gpu"
)

func main() {
	fmt.Println("engine", eng.Value())
	fmt.Println("gpu", gpu.Name())
}
