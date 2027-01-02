// Package core is a stand-in for the engine's core package, with only what
// the tests need.
package core

import "time"

type Stage uint8

const (
	PreUpdate Stage = iota
	FixedUpdate
	Update
)

type SystemCtx struct{ app *App }

func (c *SystemCtx) Time() FrameTime { return FrameTime{} }

type System struct {
	Name string
	Run  func(*SystemCtx)
}

type App struct{ clock Clock }

func (a *App) AddSystem(stage Stage, s System) error { return nil }
func (a *App) Clock() *Clock                         { return &a.clock }
func (a *App) Rendering() bool                       { return true }
func (a *App) AppState() int                         { return 0 }

type Clock struct{}

func (c *Clock) Tick() uint64   { return 0 }
func (c *Clock) Alpha() float32 { return 0 }

type FrameTime struct {
	Tick     uint64
	TickRate int
	Frame    uint64
	Delta    time.Duration
	Alpha    float32
	Ticks    int
}
