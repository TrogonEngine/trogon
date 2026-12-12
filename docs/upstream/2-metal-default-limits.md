Metal: RequestDevice refuses gputypes.DefaultLimits() (adapter reports MaxNonSamplerBindings = 0)

**Version:** wgpu v0.35.6, gputypes v0.9.2, macOS on Intel and Apple Silicon (GitHub's `macos-15-intel` and `macos-latest` runners, Apple Paravirtual device).

**What happens.** Requesting a device with the standard WebGPU limits fails on Metal:

```go
dev, err := adapter.RequestDevice(&wgpu.DeviceDescriptor{
	RequiredLimits: gputypes.DefaultLimits(),
})
// err: limit MaxNonSamplerBindings = 1000000 is better than the adapter's 0
```

The same call succeeds on Vulkan (lavapipe, Windows) and DX12 (WARP).

**Cause (read in source).** The Metal adapter's limits table in `internal/hal/metal/api.go` (around line 120) does not set `MaxNonSamplerBindings`, so it stays 0, and the limit check rejects any request above it. Every program that uses the default limits fails at start-up on every Mac.

**Workaround.** Request `adapter.Limits()` instead of the defaults.

**Suggested fix.** Set `MaxNonSamplerBindings` in the Metal adapter's limits (to the WebGPU default of 1,000,000, or what Metal's argument tables allow), and perhaps make the check name the field the adapter left unset.

*This report was prepared with help from an AI coding assistant; the failure is from real CI runs.*
