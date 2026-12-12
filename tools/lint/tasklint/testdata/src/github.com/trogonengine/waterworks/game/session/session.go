package session

func start() {
	go func() {}() // want `tasklint: go statement in start`
}
