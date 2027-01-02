//go:build !trogon_pass_reuse

package wgpu

// Keep independent handles by default until loaded walks show a stable tail.
const reuseNativePasses = false
