package replicate

import "github.com/trogonengine/trogon/network/netcode"

// Predictor moves the player's own entity at once, without waiting for the
// server. S is the state that a command changes, such as place and speed, and C
// the command.
//
//	state := p.Push(tick, command) // as given to SendCommand, once it took them
//
//	if tick, ok := view.Applied(); ok { // after View.Receive
//		state = p.Correct(tick, fromServer)
//	}
type Predictor[S, C any] struct {
	step    func(S, C) S
	state   S
	pending []predicted[C]
}

type predicted[C any] struct {
	tick    uint64
	command C
}

// NewPredictor starts at a state. The function returns the state after one tick
// with a command. The server must use the same one, or the player sees a small
// correction with every answer.
func NewPredictor[S, C any](start S, step func(S, C) S) *Predictor[S, C] {
	return &Predictor[S, C]{state: start, step: step}
}

// State returns the state after the last command.
func (p *Predictor[S, C]) State() S { return p.state }

// Push carries out a command and returns the state after it.
func (p *Predictor[S, C]) Push(tick uint64, command C) S {
	if n := len(p.pending); n == netcode.CommandWindow { // the server is silent
		p.pending = append(p.pending[:0], p.pending[1:]...)
	}
	p.pending = append(p.pending, predicted[C]{tick, command})
	p.state = p.step(p.state, command)
	return p.state
}

// Correct takes the server's state after the command of a tick, carries out the
// later commands on it again, and returns the result.
func (p *Predictor[S, C]) Correct(tick uint64, state S) S {
	n := 0
	for n < len(p.pending) && p.pending[n].tick <= tick {
		n++
	}
	p.pending = append(p.pending[:0], p.pending[n:]...)
	for _, c := range p.pending {
		state = p.step(state, c.command)
	}
	p.state = state
	return state
}
