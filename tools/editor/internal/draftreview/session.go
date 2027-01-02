//go:build agentapi

package draftreview

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Session shares a frozen draft until the panel closes or one proposal arrives.
type Session[T any] struct {
	Dir      string
	Pending  <-chan T
	pending  chan T
	process  func([]byte) (bool, T, error)
	info     json.RawMessage
	listener net.Listener
	mu       sync.Mutex
	active   net.Conn
	closed   bool
}

// Open serves the encoded snapshot for inspect requests. process validates
// each request and returns true for inspection or false with a proposal.
func Open[T any](kind string, d any, process func([]byte) (bool, T, error)) (*Session[T], error) {
	info, err := json.Marshal(d)
	if err != nil || len(info) > maxDraft {
		return nil, errors.New("draft exceeds size limit")
	}
	dir, err := os.MkdirTemp("", "trogon-"+kind+"-*")
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("unix", filepath.Join(dir, kind+".sock"))
	if err != nil {
		os.Remove(dir)
		return nil, err
	}
	ch := make(chan T, 1)
	return &Session[T]{Dir: dir, Pending: ch, pending: ch, process: process, info: info, listener: ln}, nil
}

func (s *Session[T]) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	s.listener.Close()
	if s.active != nil {
		s.active.Close()
	}
	os.Remove(s.Dir)
}

func (s *Session[T]) Serve(ctx context.Context) error {
	stop := context.AfterFunc(ctx, s.Close)
	defer stop()
	defer s.Close()
	defer close(s.pending)
	for {
		conn, err := s.listener.Accept()
		if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
			if conn != nil {
				conn.Close()
			}
			return nil
		}
		if err != nil {
			return err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			conn.Close()
			return nil
		}
		s.active = conn
		s.mu.Unlock()
		done := s.handle(conn)
		conn.Close()
		if done {
			return nil
		}
	}
}

func (s *Session[T]) handle(conn net.Conn) bool {
	if conn.SetDeadline(time.Now().Add(4*time.Second)) != nil {
		return false
	}
	data, err := bufio.NewReader(io.LimitReader(conn, MaxRequest+1)).ReadBytes('\n')
	if err != nil {
		return false
	}
	inspect, p, err := s.process(data[:len(data)-1])
	send := json.NewEncoder(conn)
	if err == nil && inspect {
		_ = send.Encode(response{Data: s.info})
		return false
	}
	if err == nil {
		_ = send.Encode(response{Data: json.RawMessage(`{"status":"queued for Studio review"}`)})
		s.pending <- p
		return true
	}
	_ = send.Encode(response{Error: err.Error()})
	return false
}
