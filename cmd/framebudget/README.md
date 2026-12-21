# Measuring completed frames

Run `go run -tags trogon_rayquery ./cmd/framebudget` in the SDK module.
Choose a physical Vulkan device with the platform’s driver selection.
The command rejects software adapters. Use `-preset Low`, `-preset Default`
or `-preset High` to compare profiles on the same machine.

| Automatic choice | Output | Internal scene | Frame time target |
| --- | --- | --- | --- |
| Integrated GPU, Low | 960 × 540 | 720 × 405 | 33.33 ms |
| Discrete GPU, Default | 960 × 540 | 960 × 540 | 16.67 ms |
| Explicit High | 960 × 540 | 960 × 540 | Same target as the adapter tier |

All runs use temporal AA, 512-texel shadow maps and a 32-texel probe
setting. Low reduces the number of cascades and the scene resolution.
Default uses full resolution. High requests scene rays. The discrete
configuration requests hardware ray queries. Read NativeRays in each
measurement to check which runs used them. Hardware ray queries require
device and driver support plus the ray query build tag. The portable
traversal path runs on GPU compute.

The command records 120 samples per workload by default. Each sample
includes the scene update, rendering, any retries until ready and a GPU
completion wait. Startup separately measures renderer initialization,
prewarming and the first completed scene after device creation. The first
use workload replaces a sphere with a freshly uploaded mesh on every frame.
Travel orbits the camera, teleport changes its azimuth by 2.4 radians with
an explicit camera cut, and crowd deforms 256 two-joint box proxies.
The last case measures animation and drawing overhead with simple geometry.

The JSON includes the median, nearest-rank 95th and 99th percentiles,
maximum, number over target and peak tracked buffer and texture bytes.
Presentation, OS compositor work and real character asset costs are outside
these timings. Repeating a run with a warm cache can change the numbers.
