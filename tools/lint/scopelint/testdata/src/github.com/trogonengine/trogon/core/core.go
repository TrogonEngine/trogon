package core

// Clock is the simulation clock.
//
//god3:world
type Clock struct{ tick uint64 } // want Clock:"world-scoped"

// EventBus is the simulation event bus.
//
//god3:world
type EventBus struct{ q []int } // want EventBus:"world-scoped"

type frameState struct {
	clock  Clock
	events EventBus
}

type sched struct{ n int }

// World is one world; holding a pointer to one is not world data.
//
//god3:scope
type World struct { // want World:"scope"
	app   *App
	clock Clock
}

// SystemCtx is what a system gets.
type SystemCtx struct{ app *App }

// App is the application.
//
//god3:scope
type App struct { // want App:"scope"
	frame  frameState // allowed by allow.txt
	sched  sched
	worlds []*World
	ctxs   []SystemCtx
	stray  []Clock // want `scopelint: App.stray holds world-scoped core.Clock`
}

// Plugin is a plugin.
type Plugin interface {
	ID() string
	Build(*App) error
}
