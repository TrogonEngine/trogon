// Package luatool executes trusted project tools in a fresh Lua state.
// The host explicitly supplies the tools' game or editor API. No filesystem
// API, processes, network, native modules or ambient package path are opened.
package luatool

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"time"

	lua "github.com/yuin/gopher-lua"
)

const MaxSource = 1 << 20

var moduleName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

func ValidName(name string) bool { return moduleName.MatchString(name) }

// Sources contains every file consumed, including imports. A preview can
// check these again at commit without running the script a second time.
type Sources map[string][]byte

func read(files fs.FS, name string) ([]byte, error) {
	if !ValidName(name) {
		return nil, errors.New("expected a module name starting with a letter, using letters, digits, dashes or underscores")
	}
	filename := name + ".lua"
	info, err := fs.Lstat(files, filename)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxSource {
		return nil, fmt.Errorf("%s must be a regular Lua file up to 1 MiB", filename)
	}
	f, err := files.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxSource+1))
	if len(data) > MaxSource {
		return nil, fmt.Errorf("%s exceeds 1 MiB", filename)
	}
	return data, err
}

func (s Sources) Check(files fs.FS) error {
	for name, previous := range s {
		now, err := read(files, name)
		if err != nil {
			return err
		}
		if !bytes.Equal(now, previous) {
			return fmt.Errorf("%s.lua changed. Preview it again", name)
		}
	}
	return nil
}

// Run executes entry.lua and its imports with a one-second ceiling.
// Like Go tools, Lua tools must be trusted. A time limit catches accidental
// infinite loops but does not isolate memory from the host process.
func Run(ctx context.Context, files fs.FS, entry string, api map[string]lua.LGFunction) (Sources, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	l := lua.NewState(lua.Options{SkipOpenLibs: true, CallStackSize: 128, RegistrySize: 4096, RegistryMaxSize: 32768, RegistryGrowStep: 1024})
	defer l.Close()
	l.SetContext(ctx)
	for _, fn := range []lua.LGFunction{lua.OpenBase, lua.OpenMath, lua.OpenTable, lua.OpenString} {
		if err := l.CallByParam(lua.P{Fn: l.NewFunction(fn), NRet: 0, Protect: true}); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{"dofile", "loadfile", "load", "loadstring", "module", "print", "_printregs", "collectgarbage", "getfenv", "setfenv", "newproxy"} {
		l.SetGlobal(name, lua.LNil)
	}
	for name, fn := range api {
		l.SetGlobal(name, l.NewFunction(fn))
	}
	loaded := map[string]lua.LValue{}
	sources := Sources{}
	total := 0
	var run func(string) (lua.LValue, error)
	run = func(name string) (lua.LValue, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if val, ok := loaded[name]; ok {
			return val, nil
		}
		if _, ok := sources[name]; ok {
			return nil, fmt.Errorf("recursive import of %s", name)
		}
		if len(sources) >= 32 {
			return nil, errors.New("a tool may use up to 32 modules")
		}
		src, err := read(files, name)
		if err != nil {
			return nil, err
		}
		total += len(src)
		if total > MaxSource {
			return nil, errors.New("Lua sources exceed 1 MiB")
		}
		sources[name] = src
		fn, err := l.Load(bytes.NewReader(src), name+".lua")
		if err != nil {
			return nil, err
		}
		if err = l.CallByParam(lua.P{Fn: fn, NRet: 1, Protect: true}); err != nil {
			return nil, err
		}
		val := l.Get(-1)
		l.Pop(1)
		if val == lua.LNil {
			val = lua.LTrue
		}
		loaded[name] = val
		return val, nil
	}
	l.SetGlobal("require", l.NewFunction(func(l *lua.LState) int {
		val, err := run(l.CheckString(1))
		if err != nil {
			l.RaiseError("%s", err)
			return 0
		}
		l.Push(val)
		return 1
	}))
	if _, err := run(entry); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return sources, nil
}
