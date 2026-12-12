// Command probe reports what the Windows loader applied from its manifest.
// The winmanifest tests build it with generated .syso files and run it on
// Windows.
package main

import (
	"fmt"
	"os"
	"syscall"
)

func main() {
	if len(os.Args) > 1 {
		return // built only to be inspected
	}
	user32 := syscall.NewLazyDLL("user32.dll")
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	ntdll := syscall.NewLazyDLL("ntdll.dll")

	ctx, _, _ := user32.NewProc("GetThreadDpiAwarenessContext").Call()
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is (HANDLE)-4.
	pmv2, _, _ := user32.NewProc("AreDpiAwarenessContextsEqual").Call(ctx, ^uintptr(3))
	acp, _, _ := kernel32.NewProc("GetACP").Call()
	longPaths, _, _ := ntdll.NewProc("RtlAreLongPathsEnabled").Call()
	fmt.Printf("per-monitor-v2=%d acp=%d long-paths=%d\n", pmv2, acp, longPaths&0xff)
}
