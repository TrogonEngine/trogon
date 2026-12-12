package allowed

type Watcher struct{}

func (w *Watcher) loop() {}

func (w *Watcher) start() {
	go w.loop() // allowed by allow.txt
}

func (w *Watcher) restart() {
	go w.loop() // want `tasklint: go statement in Watcher.restart`
}
