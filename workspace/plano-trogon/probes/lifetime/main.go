// Each invocation owns one process. Stop on the first broken adapter, keeping
// the JSON lines already written even if a native driver aborts mid-cycle.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/gogpu/gputypes"
	gpu "github.com/trogonengine/gpu"
)

var output = json.NewEncoder(os.Stdout)

func sample(index int, phase string, info gputypes.AdapterInfo, err error) {
	raw, readErr := os.ReadFile("/proc/self/status")
	if readErr != nil {
		panic(readErr)
	}
	row := map[string]any{"index": index, "phase": phase, "pid": os.Getpid()}
	for _, s := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(s)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "VmRSS:", "VmHWM:", "VmSize:", "Threads:":
			n, e := strconv.Atoi(fields[1])
			if e != nil {
				panic(e)
			}
			row[strings.TrimSuffix(fields[0], ":")] = n
		}
	}
	fds, e := os.ReadDir("/proc/self/fd")
	if e != nil {
		panic(e)
	}
	row["fds"] = len(fds)
	if info.Name != "" {
		row["adapter"] = info
	}
	if err != nil {
		row["error"] = err.Error()
	}
	if e = output.Encode(row); e != nil {
		panic(e)
	}
}

func request(index int) (gputypes.AdapterInfo, error) {
	var empty gputypes.AdapterInfo
	instance, err := gpu.CreateInstance(&gpu.InstanceDescriptor{Backends: gputypes.BackendsVulkan})
	if err != nil || instance == nil {
		return empty, fmt.Errorf("CreateInstance: %v", err)
	}
	defer instance.Release()
	a, err := instance.RequestAdapter(&gpu.RequestAdapterOptions{})
	if err != nil || a == nil {
		return empty, fmt.Errorf("RequestAdapter: %v", err)
	}
	defer a.Release()
	info := a.Info()
	if info.Backend != gputypes.BackendVulkan || info.Name == "" {
		return info, fmt.Errorf("unexpected adapter: %+v", info)
	}
	sample(index, "requested", info, nil)
	return info, nil
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for i := 1; i <= 32; i++ {
		fmt.Fprintln(os.Stderr, "cycle", i)
		sample(i, "begin", gputypes.AdapterInfo{}, nil)
		adapter, err := request(i)
		sample(i, "released", adapter, err)
		if err != nil {
			os.Exit(1)
		}
	}
}
