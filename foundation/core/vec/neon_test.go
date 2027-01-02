//go:build goexperiment.simd

package vec_test

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

// Exercise the ARM64 backend even when running the scalar comparison tests
// on an x86 host. A missing build tag must not quietly select scalar kernels.
func TestNEONKernels(t *testing.T) {
	if vec.NEON() != (runtime.GOARCH == "arm64") {
		t.Fatalf("NEON() = %v on %s", vec.NEON(), runtime.GOARCH)
	}
	if testing.Short() {
		t.Skip("cross-compiles the package for arm64")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("go command not found: %v", err)
	}
	cmd := exec.Command(goTool, "build", "-gcflags=-S", ".")
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS=", "GOEXPERIMENT=simd")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build for arm64: %v\n%s", err, out)
	}
	for _, name := range []string{"mulColumns", "mulAffineColumns", "directionBlocks", "blendBlocks", "mixBlocks"} {
		_, listing, ok := bytes.Cut(out, []byte("vec."+name+" STEXT"))
		if !ok {
			t.Errorf("missing arm64 code for %s", name)
			continue
		}
		listing, _, _ = bytes.Cut(listing, []byte(" STEXT"))
		for _, op := range []string{"VFMUL", "VFADD"} {
			if !bytes.Contains(listing, []byte("\t"+op+"\tV")) {
				t.Errorf("%s has no %s", name, op)
			}
		}
	}
}
