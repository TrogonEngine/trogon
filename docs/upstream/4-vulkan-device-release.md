Vulkan: Device.Release() destroys the VkDevice while its child objects are still alive

**Version:** wgpu v0.35.6, Linux, Vulkan (lavapipe) with the Khronos validation layers.

**What happens.** Releasing a device before one of its buffers makes wgpu call `vkDestroyDevice` with the `VkBuffer` still alive. The validation layer reports:

```
VUID-vkDestroyDevice-device-05137 ... For VkDevice 0x..., VkBuffer 0x... has not been destroyed.
The Vulkan spec states: All child objects created on device must have been destroyed prior to destroying device
```

Lavapipe does not crash, and releasing the buffer afterwards raises no second error, but on a real driver this is undefined behaviour. It matters most when recovering from device loss, where an application drops the device and many resources at once in no guaranteed order.

**Reproduction:**

```go
inst, _ := wgpu.CreateInstance(&wgpu.InstanceDescriptor{
	Backends: gputypes.BackendsVulkan,
	Flags:    gputypes.InstanceFlagsDebug, // loads the validation layer
})
adapter, _ := inst.RequestAdapter(&wgpu.RequestAdapterOptions{})
dev, _ := adapter.RequestDevice(&wgpu.DeviceDescriptor{RequiredLimits: adapter.Limits()})
buf, _ := dev.CreateBuffer(&wgpu.BufferDescriptor{Size: 64, Usage: wgpu.BufferUsageCopyDst})
dev.Release() // validation error here: the buffer is still alive
buf.Release()
adapter.Release()
inst.Release()
```

Run with the Khronos validation layers installed (`vulkan-validationlayers` on Debian and Ubuntu).

**Cause (read in source).** `Device.Release` destroys the HAL device and only then marks the device lost (`internal/device/device_native.go`, lines 1804–1815). It does not wait for or destroy the device's remaining resources.

**Expected.** WebGPU lets an application destroy a device that still has resources. Rust wgpu keeps the native device alive until its last child is dropped. Either approach (reference-count the device, or destroy the children first and make their later `Release` a no-op) would satisfy the Vulkan rule.

*This report was prepared with help from an AI coding assistant; the validation message is from a real run.*
