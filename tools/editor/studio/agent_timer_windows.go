package studio

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows interrupt time can stay unchanged for many simulation ticks.
// Measure the interval with the performance counter, leaving the system
// timer resolution and the game's own tick rate alone.
var (
	scenarioKernel    = windows.NewLazySystemDLL("kernel32.dll")
	scenarioCounter   = scenarioKernel.NewProc("QueryPerformanceCounter")
	scenarioFrequency = scenarioKernel.NewProc("QueryPerformanceFrequency")
)

type scenarioTimer struct {
	hz, begin, end int64
}

func (t *scenarioTimer) start() {
	if t.hz == 0 {
		scenarioFrequency.Call(uintptr(unsafe.Pointer(&t.hz)))
	}
	if ok, _, _ := scenarioCounter.Call(uintptr(unsafe.Pointer(&t.begin))); ok == 0 {
		t.hz = 0
	}
}

func (t *scenarioTimer) elapsedMS() (float64, error) {
	ok, _, _ := scenarioCounter.Call(uintptr(unsafe.Pointer(&t.end)))
	if ok == 0 || t.hz <= 0 || t.end < t.begin {
		return 0, errors.New("cannot measure the simulation tick with the Windows performance counter")
	}
	return float64(t.end-t.begin) * 1000 / float64(t.hz), nil
}
