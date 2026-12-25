package netcode

import "errors"

const (
	// MaxState is the largest state, in bytes.
	MaxState = MTU - headerSize - tagSize
	// MaxVoice is the largest piece of voice, in bytes.
	MaxVoice = 512
	// StateWindow is how many states wait for RecvState, and pieces of voice
	// for RecvVoice.
	StateWindow = 64
)

// ErrStateSize means a state or a piece of voice that is empty or too large.
var ErrStateSize = errors.New("netcode: state is empty or too large")

// SendState sends b at once in a packet of its own. Unlike a command it is sent
// a single time: it can get lost, and it can arrive after a later one, but
// never twice. It has no pace either, so the caller limits how much it sends.
func (p *Peer) SendState(b []byte) error { return p.sendOnce(kindState, b, MaxState) }

// SendVoice sends b like a state, but apart from them, so that a voice and a
// world can share a session. Package voice makes the pieces.
func (p *Peer) SendVoice(b []byte) error { return p.sendOnce(kindVoice, b, MaxVoice) }

func (p *Peer) sendOnce(kind byte, b []byte, limit int) error {
	if p.state != stateLive || p.counter >= maxCounter {
		return ErrNotConnected
	}
	if len(b) == 0 || len(b) > limit {
		return ErrStateSize
	}
	p.sealAs(kind, b)
	return nil
}

// RecvState returns the next state that arrived, in the order of arrival. The
// bytes are valid until the next Poll.
func (p *Peer) RecvState() (b []byte, ok bool) { return p.states.take() }

// RecvVoice is RecvState for what SendVoice sent.
func (p *Peer) RecvVoice() (b []byte, ok bool) { return p.voices.take() }

// stateQueue is a ring of states that have arrived.
type stateQueue struct {
	slots       [][]byte // StateWindow of them, once a state arrives
	sizes       [StateWindow]uint16
	first, size int
}

func (q *stateQueue) push(b []byte, limit int) {
	if len(b) > limit {
		return // no correct peer sends it
	}
	if q.slots == nil {
		q.slots = make([][]byte, StateWindow)
		all := make([]byte, StateWindow*limit)
		for i := range q.slots {
			q.slots[i] = all[i*limit : (i+1)*limit]
		}
	}
	if q.size == StateWindow { // the oldest is worth the least
		q.first = (q.first + 1) % StateWindow
		q.size--
	}
	i := (q.first + q.size) % StateWindow
	q.sizes[i] = uint16(copy(q.slots[i], b))
	q.size++
}

func (q *stateQueue) take() ([]byte, bool) {
	if q.size == 0 {
		return nil, false
	}
	i := q.first
	q.first = (q.first + 1) % StateWindow
	q.size--
	return q.slots[i][:q.sizes[i]], true
}
