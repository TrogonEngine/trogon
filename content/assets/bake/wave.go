package bake

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// DecodeWAV imports interleaved mono/stereo RIFF PCM or IEEE float samples.
// Loop points use source frames, excluding the end. Both zero disables looping.
func DecodeWAV(data []byte, start, end int) (*audio.Clip, error) {
	return decodeWAV(data, start, end, math.MaxInt64)
}

func decodeWAV(data []byte, start, end int, maxBytes int64) (*audio.Clip, error) {
	le := binary.LittleEndian
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" || uint64(le.Uint32(data[4:])) != uint64(len(data)-8) {
		return nil, fmt.Errorf("invalid RIFF/WAVE header")
	}
	var format, pcm []byte
	for data = data[12:]; len(data) > 0; {
		if len(data) < 8 {
			return nil, fmt.Errorf("short WAV chunk header")
		}
		name := string(data[:4])
		size := uint64(le.Uint32(data[4:]))
		data = data[8:]
		if size > uint64(len(data)) {
			return nil, fmt.Errorf("truncated WAV chunk %q", name)
		}
		switch name {
		case "fmt ":
			if format != nil {
				return nil, fmt.Errorf("duplicate WAV format")
			}
			format = data[:size]
		case "data":
			if pcm != nil {
				return nil, fmt.Errorf("duplicate WAV data")
			}
			pcm = data[:size]
		}
		// Many writers leave out the padding byte after an odd last chunk.
		data = data[min(size+size&1, uint64(len(data))):]
	}
	if len(format) < 16 || len(pcm) == 0 {
		return nil, fmt.Errorf("missing WAV format or samples")
	}
	codec := le.Uint16(format)
	channels, rate := int(le.Uint16(format[2:])), int(le.Uint32(format[4:]))
	bits := int(le.Uint16(format[14:]))
	if codec == 0xfffe {
		// WAVE_FORMAT_EXTENSIBLE. Accept conventional centre mono and L/R stereo.
		if len(format) < 40 || le.Uint16(format[16:]) != 22 || int(le.Uint16(format[18:])) != bits || string(format[26:40]) != "\x00\x00\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71" {
			return nil, fmt.Errorf("invalid extended WAV format")
		}
		mask := le.Uint32(format[20:])
		if mask != 0 && (channels == 1 && mask != 4 || channels == 2 && mask != 3) {
			return nil, fmt.Errorf("unsupported WAV speaker mask %#x", mask)
		}
		codec = le.Uint16(format[24:])
	}
	if !(codec == 1 && (bits == 16 || bits == 24 || bits == 32) || codec == 3 && bits == 32) {
		return nil, fmt.Errorf("unsupported WAV encoding %d/%d", codec, bits)
	}
	stride := bits / 8
	block := stride * channels
	if channels < 1 || channels > 2 || rate < 8000 || rate > 384000 || int(le.Uint16(format[12:])) != block || le.Uint32(format[8:]) != uint32(rate*block) || len(pcm)%block != 0 {
		return nil, fmt.Errorf("invalid WAV channel count, rate or alignment")
	}
	if start < 0 || end < 0 || end > len(pcm)/block || (start != 0 || end != 0) && start >= end {
		return nil, fmt.Errorf("invalid WAV loop [%d,%d)", start, end)
	}
	if int64(len(pcm)/stride)*4 > maxBytes {
		return nil, fmt.Errorf("decoded WAV exceeds file limit")
	}
	clip := &audio.Clip{Format: audio.Format{Rate: rate, Channels: channels}, PCM: make([]float32, len(pcm)/stride), LoopStart: start, LoopEnd: end}
	for i := range clip.PCM {
		switch {
		case codec == 3:
			f := math.Float32frombits(le.Uint32(pcm))
			if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
				return nil, fmt.Errorf("non-finite WAV sample %d", i)
			}
			clip.PCM[i] = f
		case bits == 16:
			clip.PCM[i] = float32(int16(le.Uint16(pcm))) / 32768
		case bits == 24:
			x := int32(pcm[0])<<8 | int32(pcm[1])<<16 | int32(pcm[2])<<24
			clip.PCM[i] = float32(x) / 2147483648
		default:
			clip.PCM[i] = float32(int32(le.Uint32(pcm))) / 2147483648
		}
		pcm = pcm[stride:]
	}
	return clip, nil
}
