Expose optional local heap budget and usage on the GPU device

On Linux amd64 with a GeForce RTX 3070 Ti, Vulkan exposes
`VK_EXT_memory_budget`. With wgpu v0.35.6 I can get the native handles,
but I haven't found a portable way to read the current device-local
budget and usage in bytes. Is there an existing query for this?

To compare the two interfaces on a Vulkan host, in an empty directory run

```sh
go mod init example.org/memory
go get github.com/gogpu/wgpu@v0.35.6
go doc github.com/gogpu/wgpu.Adapter
go doc github.com/gogpu/wgpu.Device
go doc github.com/gogpu/gputypes.AdapterInfo
vulkaninfo | grep -E 'deviceName|VK_EXT_memory_budget|budget ='
```

The driver reported a 7.05 GiB budget for the first heap at the time of
the check. That value can change as other applications start. Knowing the
current process usage as well would let applications select a smaller mip
chain before allocating a texture. A query could signal unavailable data
on unsupported drivers. A per-resource maximum from adapter limits cannot
answer how much headroom remains.

Written with AI-assisted tools.
