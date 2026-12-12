package main

// The Windows build embeds the engine's application manifest (per-monitor
// DPI v2, long paths, UTF-8 code page, common controls) from the .syso
// files this writes. See tools/winmanifest. A windowed release is linked
// with -ldflags=-H=windowsgui, so no console opens with it
// (TestWindowsBuild).
//go:generate go run ../../tools/winmanifest -name god3.window
