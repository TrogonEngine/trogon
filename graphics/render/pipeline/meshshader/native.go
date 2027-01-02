//go:build linux && trogon_meshshader

package meshshader

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const available = true

// Keep shader compilation under the same build constraint as the Vulkan helper.
//go:generate glslc --target-env=vulkan1.3 -O preview.mesh -o mesh.spv
//go:generate glslc --target-env=vulkan1.3 -O preview.frag -o frag.spv
//go:generate sh -c "sha256sum preview.mesh preview.frag mesh.spv frag.spv > shaders.sha256"

//go:embed mesh.spv
var meshCode []byte

//go:embed frag.spv
var fragCode []byte

// The helper owns its Vulkan device, geometry and render targets. A scene
// only exchanges commands and tightly packed pixels after initialization.
type nativeScene struct {
	cmd     *exec.Cmd
	in      io.WriteCloser
	out     io.ReadCloser
	pixels  int
	scratch []byte
}

func meshHelper() (string, error) {
	if p := os.Getenv("TROGON_MESHSHADER_HELPER"); p != "" {
		if !filepath.IsAbs(p) {
			return "", errors.New("meshshader: TROGON_MESHSHADER_HELPER requires an absolute path")
		}
		return p, nil
	}
	const name = "trogon-meshshader"
	if exe, err := os.Executable(); err == nil {
		if p, err := exec.LookPath(filepath.Join(filepath.Dir(exe), name)); err == nil {
			return p, nil
		}
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("meshshader: install %s next to the executable or on PATH: %w", name, gfx.ErrUnsupported)
	}
	return p, nil
}

func (n *nativeScene) result() error {
	var b [4]byte
	if _, err := io.ReadFull(n.out, b[:]); err != nil {
		return fmt.Errorf("meshshader: reading Vulkan status: %w", err)
	}
	switch code := int32(binary.NativeEndian.Uint32(b[:])); code {
	case 0:
		return nil
	case -7, -8, -9:
		return gfx.ErrUnsupported
	default:
		return fmt.Errorf("meshshader: Vulkan result %d", code)
	}
}

// Stream fixed-size chunks even for large geometry uploads. Avoid keeping
// a second byte copy of the scene alongside the original uint32 buffer.
func (n *nativeScene) words(values []uint32) error {
	for _, v := range values {
		n.scratch = binary.NativeEndian.AppendUint32(n.scratch, v)
		if len(n.scratch) == cap(n.scratch) {
			if err := n.flush(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (n *nativeScene) flush() error {
	if len(n.scratch) == 0 {
		return nil
	}
	_, err := n.in.Write(n.scratch)
	n.scratch = n.scratch[:0]
	return err
}

// A driver stall must not hold Studio open indefinitely. The same scene
// cannot be reused after an interrupted exchange.
func (n *nativeScene) exchange(fn func() error) error {
	if n.cmd == nil {
		return gfx.ErrClosed
	}
	proc := n.cmd.Process
	timer := time.AfterFunc(30*time.Second, func() { _ = proc.Kill() })
	err := fn()
	if !timer.Stop() {
		err = errors.New("meshshader: Vulkan helper timed out")
	}
	if err != nil {
		n.close()
	}
	return err
}

func (n *nativeScene) open(w, h int, data []uint32, groups uint32) error {
	helper, err := meshHelper()
	if err != nil {
		return err
	}
	cmd := exec.Command(helper)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return fmt.Errorf("meshshader: starting helper: %w", err)
	}
	*n = nativeScene{cmd: cmd, in: in, out: out, pixels: w * h * 4, scratch: make([]byte, 0, 32<<10)}
	return n.exchange(func() error {
		header := []uint32{0x4d534831, uint32(w), uint32(h), uint32(len(data)), groups, uint32(len(meshCode)), uint32(len(fragCode))}
		if err := n.words(header); err != nil {
			return err
		}
		if err := n.words(data); err != nil {
			return err
		}
		if err := n.flush(); err != nil {
			return err
		}
		if _, err := in.Write(meshCode); err != nil {
			return err
		}
		if _, err := in.Write(fragCode); err != nil {
			return err
		}
		return n.result()
	})
}

func (n *nativeScene) submit(draws []command, pixels []byte) error {
	if len(draws) > 1<<20 || len(pixels) < n.pixels {
		return errors.New("meshshader: invalid frame size")
	}
	return n.exchange(func() error {
		if err := n.words([]uint32{uint32(len(draws))}); err != nil {
			return err
		}
		for i := range draws {
			if err := n.words(draws[i][:]); err != nil {
				return err
			}
		}
		if err := n.flush(); err != nil {
			return err
		}
		if err := n.result(); err != nil {
			return err
		}
		_, err := io.ReadFull(n.out, pixels[:n.pixels])
		return err
	})
}

func (n *nativeScene) close() {
	if n.cmd == nil {
		return
	}
	cmd := n.cmd
	timer := time.AfterFunc(2*time.Second, func() { _ = cmd.Process.Kill() })
	_ = n.in.Close()
	_ = n.out.Close()
	_ = cmd.Wait()
	timer.Stop()
	*n = nativeScene{}
}
