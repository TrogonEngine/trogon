// Package script runs a trusted project's Lua transform callbacks. One Program
// belongs to one game object. Call methods only on its update goroutine.
package script

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"

	lua "github.com/yuin/gopher-lua"
)

type Program struct{ l *lua.LState }

func Load(ctx context.Context, file string) (*Program, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if len(b) > 262144 {
		return nil, errors.New("Lua source exceeds 256 KiB")
	}
	l := lua.NewState(lua.Options{SkipOpenLibs: true})
	l.SetContext(ctx)
	lua.OpenMath(l)
	l.SetTop(0)
	fn, err := l.Load(bytes.NewReader(b), file)
	if err == nil {
		err = l.CallByParam(lua.P{Fn: fn, Protect: true})
	}
	if err != nil {
		l.Close()
		return nil, err
	}
	return &Program{l}, nil
}

func (p *Program) Close() { p.l.Close() }

// Call invokes name(x,y,z,value) returning the replacement position.
// For update pass elapsed time. For Studio's move pass the selection index.
func (p *Program) Call(ctx context.Context, name string, at [3]float64, value float64) ([3]float64, error) {
	l := p.l
	l.SetContext(ctx)
	defer l.SetTop(l.GetTop())
	err := l.CallByParam(lua.P{Fn: l.GetGlobal(name), Protect: true, NRet: 3}, lua.LNumber(at[0]), lua.LNumber(at[1]), lua.LNumber(at[2]), lua.LNumber(value))
	if err != nil {
		return at, err
	}
	var out [3]float64
	for i := range out {
		v, ok := l.Get(i - 3).(lua.LNumber)
		if !ok || math.IsNaN(float64(v)) || math.Abs(float64(v)) > 1e7 {
			return at, errors.New("expected three finite position numbers")
		}
		out[i] = float64(v)
	}
	return out, nil
}
