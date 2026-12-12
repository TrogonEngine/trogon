package pool

func run(f func()) {
	go f() // core/ starts goroutines itself
}
