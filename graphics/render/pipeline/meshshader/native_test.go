//go:build linux && trogon_meshshader

package meshshader

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Exercise a short pixel read without a Vulkan driver or a helper on PATH.
func TestMain(m *testing.M) {
	if os.Getenv("TROGON_TEST_MESH_CHILD") == "short" {
		os.Exit(truncatedFrame())
	}
	os.Exit(m.Run())
}

func truncatedFrame() int {
	var h [7]uint32
	if err := binary.Read(os.Stdin, binary.NativeEndian, &h); err != nil || h[0] != 0x4d534831 || h[1] != 2 || h[2] != 1 || h[3] != 16385 {
		return 2
	}
	if _, err := io.CopyN(io.Discard, os.Stdin, int64(4*h[3]+h[5]+h[6])); err != nil {
		return 3
	}
	if err := binary.Write(os.Stdout, binary.NativeEndian, int32(0)); err != nil {
		return 4
	}
	var count uint32
	if err := binary.Read(os.Stdin, binary.NativeEndian, &count); err != nil || count != 1 {
		return 5
	}
	var draw command
	if err := binary.Read(os.Stdin, binary.NativeEndian, &draw); err != nil || draw[32] != 1 {
		return 6
	}
	if _, err := os.Stdout.Write(make([]byte, 4+3)); err != nil {
		return 7
	}
	return 0
}

func TestMeshHelperTruncatedFrame(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TROGON_MESHSHADER_HELPER", self)
	t.Setenv("TROGON_TEST_MESH_CHILD", "short")
	var n nativeScene
	if err := n.open(2, 1, make([]uint32, 16385), 1); err != nil {
		t.Fatal(err)
	}
	defer n.close()
	child := n.cmd
	if err := n.submit([]command{{32: 1}}, make([]byte, 8)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	if child.ProcessState == nil || !child.ProcessState.Success() || n.cmd != nil {
		t.Fatal("helper was not reaped after partial reply", child.ProcessState)
	}
	if err := n.submit(nil, nil); !errors.Is(err, gfx.ErrClosed) {
		t.Fatal(err)
	}
}

func TestMeshHelperPath(t *testing.T) {
	t.Setenv("TROGON_MESHSHADER_HELPER", "./untrusted")
	if _, err := meshHelper(); err == nil {
		t.Fatal("accepted relative helper path")
	}
}
