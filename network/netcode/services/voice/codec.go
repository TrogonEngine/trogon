// Package voice carries the speech of players.
//
// An [Encoder] cuts what a microphone records into pieces of 20 ms and sends
// none while the player is silent. [netcode.Peer.SendVoice] sends the pieces. A
// server passes them on to the players who may hear them, after [SetTalker]. On
// the other side a [Talker] for each player who speaks puts the pieces in order,
// hides lost ones, and is a sound that the mixer plays, also at a place in the
// world.
//
// The sound is mono at 16 kHz, coded as IMA ADPCM: 171 bytes for a piece, about
// 11 kB a second with the headers of the packets. The package removes neither
// echo nor noise, so players without headphones should press a key to talk.
package voice

import (
	"encoding/binary"
	"errors"

	"github.com/trogonengine/trogon/network/netcode"
)

const (
	// Rate is the sample rate that an [Encoder] takes.
	Rate = 16000
	// Frame is how many samples a piece holds: 20 ms.
	Frame = 320

	// A piece is talker[1] flags[1] number[4] first[2] index[1] stream[2] codes[160].
	headSize  = 11
	pieceSize = headSize + Frame/2

	flagLast = 1
)

const _ = uint(netcode.MaxVoice - pieceSize)

// ErrPiece means bytes that are no piece of voice.
var ErrPiece = errors.New("voice: malformed piece")

// Check returns ErrPiece unless b is a piece of voice. A server calls it before
// it passes the piece on.
func Check(b []byte) error {
	if len(b) != pieceSize || b[1]&^flagLast != 0 || b[8] >= byte(len(steps)) || number(b) == 0 {
		return ErrPiece
	}
	return nil
}

// SetTalker writes who speaks into a piece. The server must do so, since the
// player's program could write anything.
func SetTalker(b []byte, player uint8) { b[0] = player }

// TalkerOf returns who speaks in a piece.
func TalkerOf(b []byte) uint8 { return b[0] }

func number(b []byte) uint32 { return binary.BigEndian.Uint32(b[2:]) }

// stream tells the pieces of one Encoder from those of the next.
func stream(b []byte) uint16 { return binary.BigEndian.Uint16(b[9:]) }

// steps and moves are the tables of IMA ADPCM.
var steps = [89]int32{
	7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45, 50, 55, 60, 66, 73, 80, 88, 97, 107,
	118, 130, 143, 157, 173, 190, 209, 230, 253, 279, 307, 337, 371, 408, 449, 494, 544, 598, 658, 724, 796, 876, 963,
	1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066, 2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358, 5894,
	6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899, 15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767,
}

var moves = [8]int32{-1, -1, -1, -1, 2, 4, 6, 8}

// adpcm is the state that both sides share.
type adpcm struct{ value, index int32 }

// next follows a code and returns the sample.
func (s *adpcm) next(code byte) int32 {
	step := steps[s.index]
	d := step >> 3
	if code&4 != 0 {
		d += step
	}
	if code&2 != 0 {
		d += step >> 1
	}
	if code&1 != 0 {
		d += step >> 2
	}
	if code&8 != 0 {
		d = -d
	}
	s.value = max(-32768, min(s.value+d, 32767))
	s.index = max(0, min(s.index+moves[code&7], int32(len(steps)-1)))
	return s.value
}

func (s *adpcm) encode(sample int32) byte {
	d, code := sample-s.value, byte(0)
	if d < 0 {
		d, code = -d, 8
	}
	step := steps[s.index]
	if d >= step {
		code |= 4
		d -= step
	}
	if d >= step>>1 {
		code |= 2
		d -= step >> 1
	}
	if d >= step>>2 {
		code |= 1
	}
	s.next(code)
	return code
}

// decode fills out with the samples of a checked piece.
func decode(b []byte, out *[Frame]float32) {
	s := adpcm{int32(int16(binary.BigEndian.Uint16(b[6:]))), int32(b[8])}
	for i := range out {
		out[i] = float32(s.next(b[headSize+i/2]>>(4*(i&1))&15)) / 32768
	}
}
