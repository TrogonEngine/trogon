package script

import (
	"context"
	"errors"
	"time"

	lua "github.com/yuin/gopher-lua"
)

// Entity owns one script instance. The caller supplies the entity's local
// position from its update system. Init and Destroy are optional. Update
// runs once per tick. All callbacks return the next x, y and z.
type Entity struct {
	file    string
	program *Program
}

func Attach(ctx context.Context, file string, position *[3]float32) (*Entity, error) {
	e := &Entity{file: file}
	if err := e.Reload(ctx, position); err != nil {
		return nil, err
	}
	return e, nil
}

func transform(ctx context.Context, p *Program, fn string, pos *[3]float32, dt float64) error {
	if pos == nil {
		return errors.New("missing entity position")
	}
	if fn != "update" && p.l.GetGlobal(fn) == lua.LNil {
		return nil
	}
	next, err := p.Call(ctx, fn, [3]float64{float64(pos[0]), float64(pos[1]), float64(pos[2])}, dt)
	if err != nil {
		return err
	}
	*pos = [3]float32{float32(next[0]), float32(next[1]), float32(next[2])}
	return nil
}

// Reload swaps in new source only after compilation and init succeed.
func (e *Entity) Reload(ctx context.Context, pos *[3]float32) error {
	p, err := Load(ctx, e.file)
	if err != nil {
		return err
	}
	if p.l.GetGlobal("update").Type() != lua.LTFunction {
		p.Close()
		return errors.New("define update(x,y,z,dt)")
	}
	if err = transform(ctx, p, "init", pos, 0); err != nil {
		p.Close()
		return err
	}
	if e.program != nil {
		e.program.Close()
	}
	e.program = p
	return nil
}

func (e *Entity) Update(ctx context.Context, pos *[3]float32, dt time.Duration) error {
	if e.program == nil || dt < 0 {
		return errors.New("detached entity or negative tick duration")
	}
	return transform(ctx, e.program, "update", pos, dt.Seconds())
}

func (e *Entity) Detach(ctx context.Context, pos *[3]float32) error {
	if e.program == nil {
		return nil
	}
	p := e.program
	e.program = nil
	defer p.Close()
	return transform(ctx, p, "destroy", pos, 0)
}
