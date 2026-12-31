package framepipe

import (
	"encoding/binary"
	"errors"
	"io"
)

// State exchanges are separate from frame sequences. No input, tick, worker
// command or image is consumed when Studio asks for a checkpoint.
type State struct {
	Capture func() ([]byte, error)
	Restore func([]byte) error
}

const (
	openMagic    = 0x4f504754
	captureMagic = 0x43504754
	restoreMagic = 0x52504754
	failedMagic  = 0x45504754
	maxState     = 1<<20 + 256 // payload and schema
	maxProblem   = 1024
)

// Open waits until the candidate is ready to receive a checkpoint. The
// previous game keeps running while the candidate initializes its plugins.
func Open(in io.Writer, out io.Reader) (bool, error) {
	if err := binary.Write(in, binary.LittleEndian, header{Magic: openMagic}); err != nil {
		return false, err
	}
	var h header
	if err := binary.Read(out, binary.LittleEndian, &h); err != nil {
		return false, err
	}
	if h != (header{Magic: openMagic, Count: h.Count}) || h.Count > 1 {
		return false, ErrFrame
	}
	return h.Count == 1, nil
}

func Capture(in io.Writer, out io.Reader) ([]byte, error) {
	if err := binary.Write(in, binary.LittleEndian, header{Magic: captureMagic}); err != nil {
		return nil, err
	}
	var h header
	if err := binary.Read(out, binary.LittleEndian, &h); err != nil {
		return nil, err
	}
	if h.Magic != captureMagic && (h.Magic != failedMagic || h.Count > maxProblem) {
		return nil, ErrFrame
	}
	data, err := readState(out, h)
	if err == nil && h.Magic == failedMagic {
		return nil, errors.New(string(data))
	}
	return data, err
}

// The first successful picture acknowledges restore. A failed restore stops
// only the candidate, with the game's diagnostic on stderr.
func Restore(in io.Writer, data []byte) error {
	return writeState(in, restoreMagic, data)
}

func readState(in io.Reader, h header) ([]byte, error) {
	if h != (header{Magic: h.Magic, Count: h.Count}) || h.Count > maxState {
		return nil, ErrFrame
	}
	data := make([]byte, h.Count)
	_, err := io.ReadFull(in, data)
	return data, err
}

func writeState(out io.Writer, magic uint32, data []byte) error {
	if len(data) > maxState {
		return ErrFrame
	}
	if err := binary.Write(out, binary.LittleEndian, header{Magic: magic, Count: uint32(len(data))}); err != nil {
		return err
	}
	n, err := out.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}

func (s *State) capture(out io.Writer) error {
	data, err := s.Capture()
	if err == nil && len(data) <= maxState {
		return writeState(out, captureMagic, data)
	}
	if err == nil {
		err = ErrFrame
	}
	// Callback failures are ordinary responses. The old game can resume.
	msg := err.Error()
	return writeState(out, failedMagic, []byte(msg[:min(len(msg), maxProblem)]))
}
