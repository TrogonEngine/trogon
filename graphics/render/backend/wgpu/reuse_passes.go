//go:build trogon_pass_reuse

package wgpu

// Opt in for profiling native pass allocation. Backends without borrowed
// pass handles still record independent passes.
const reuseNativePasses = true
