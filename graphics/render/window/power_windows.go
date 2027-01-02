package window

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func winPower() PowerStatus {
	var data struct {
		AC, Flags, Percent, Saver byte
		Remaining, Full           uint32
	}
	f := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemPowerStatus")
	ok, _, _ := f.Call(uintptr(unsafe.Pointer(&data)))
	s := PowerStatus{Percent: -1}
	if ok != 0 {
		s.Known = data.AC < 2
		s.OnBattery = data.AC == 0
		s.Battery = data.Flags&128 == 0
		if s.Battery && data.Percent <= 100 {
			s.Percent = int(data.Percent)
		}
	}
	return s
}
