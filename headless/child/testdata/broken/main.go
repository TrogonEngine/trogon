// Command broken does not compile: an agent build with a type error.
package main

func main() {
	var n int = "not a number"
	_ = n
}
