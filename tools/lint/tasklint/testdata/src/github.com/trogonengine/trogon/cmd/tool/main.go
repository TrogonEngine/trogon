package main

func main() {
	go func() {}() // want `tasklint: go statement in main`
}
