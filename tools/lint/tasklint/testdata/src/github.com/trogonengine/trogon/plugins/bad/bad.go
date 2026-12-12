package bad

type cache struct{ done chan struct{} }

func (c *cache) worker() {}

func (c *cache) start() {
	go c.worker() // want `tasklint: go statement in cache.start`
}

func spawn() {
	go func() {}() // want `tasklint: go statement in spawn`
	f := func() {
		go spawn() // want `tasklint: go statement in spawn`
	}
	f()
}

type gen[T any] struct{}

func (*gen[T]) run() {
	go func() {}() // want `tasklint: go statement in gen.run`
}
