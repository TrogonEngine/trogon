// Command demo prints the result of the scenarios in scenarios.txt.
package main

import (
	"fmt"
	"os"

	"example.com/suite/example/demo"
)

func main() {
	data, err := os.ReadFile("scenarios.txt")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	for _, line := range demo.Scenarios(string(data)) {
		fmt.Println(line)
	}
}
