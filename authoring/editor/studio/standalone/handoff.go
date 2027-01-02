package standalone

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/internal/studioupdate"
	"github.com/trogonengine/trogon/authoring/editor/studio"
)

const resumeArg = "--studio-handoff"
const fallbackArg = "--studio-handoff-original"
const failedToOpen = 75

var errOpening = errors.New("could not reopen Studio session")

// The verified child starts first, but blocks reading stdin until Run has
// released the project, window and asset watchers. No two editors write to
// the same session. The transient view state never needs a project sidecar.
type handoff struct {
	cache, current string
	child          *exec.Cmd
	pipe           io.WriteCloser
	data           []byte
}

func (h *handoff) prepare(tag string, state studio.Resume) error {
	path, err := studioupdate.Ready(h.cache, h.current)
	if err != nil {
		return err
	}
	if path == "" || !strings.HasPrefix(filepath.Base(path), tag+"_") {
		return errors.New("prepared Studio build changed")
	}
	return h.start(path, state)
}

func (h *handoff) start(path string, state studio.Resume) error {
	if h.child != nil {
		return errors.New("Studio is already restarting")
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	cmd := exec.Command(path, append([]string{resumeArg}, os.Args[1:]...)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	pipe, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		pipe.Close()
		return err
	}
	h.child, h.pipe, h.data = cmd, pipe, data
	return nil
}

func (h *handoff) finish(shutdown error) error {
	if h.child == nil {
		return shutdown
	}
	var send error
	if shutdown == nil {
		_, send = h.pipe.Write(h.data)
	}
	send = errors.Join(send, h.pipe.Close())
	err := h.child.Wait()
	if shutdown != nil {
		return errors.Join(shutdown, err)
	}
	// Recover in the original build once if the new one could not open
	// the session. Never relaunch on a normal close or a later runtime error.
	var exit *exec.ExitError
	if send == nil && !(errors.As(err, &exit) && exit.ExitCode() == failedToOpen) {
		return err
	}
	self, lookup := os.Executable()
	if lookup != nil {
		return errors.Join(lookup, send, err)
	}
	fmt.Fprintln(os.Stderr, "Recovering with the original Studio build:", errors.Join(send, err))
	args := append([]string{fallbackArg}, os.Args[1:]...)
	cmd := exec.Command(self, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(h.data), os.Stdout, os.Stderr
	return cmd.Run()
}

func readResume() (*studio.Resume, error) {
	if len(os.Args) < 2 || os.Args[1] != resumeArg {
		return nil, nil
	}
	os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
	var r studio.Resume
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 1<<20)).Decode(&r); err != nil {
		return nil, errors.Join(errOpening, err)
	}
	return &r, nil
}
