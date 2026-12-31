package plugin

import (
	"bytes"
	"encoding/binary"
	"testing"
)

type packetSink struct {
	bytes.Buffer
	writes int
}

func (s *packetSink) Write(b []byte) (int, error) {
	s.writes++
	return s.Buffer.Write(b)
}

func TestRequestPacket(t *testing.T) {
	p := new(Process)
	for i, n := range []int{0, 96, len(p.packet) - 16, len(p.packet) - 15, MaxPayload, 1} {
		seq := uint32(i + 1)
		payload := bytes.Repeat([]byte{byte(seq)}, n)
		var sink packetSink
		var reply [16]byte
		copy(reply[:], "TGP1")
		order := binary.LittleEndian
		order.PutUint32(reply[4:], seq)
		if _, err := p.roundTrip(&sink, bytes.NewReader(reply[:]), seq, FirstOperation, payload); err != nil {
			t.Fatal(err)
		}
		want := 1
		if n+16 > len(p.packet) {
			want = 2
		}
		if sink.writes != want || sink.Len() != n+16 {
			t.Fatalf("%d-byte payload took %d writes and %d bytes", n, sink.writes, sink.Len())
		}
		order.PutUint32(reply[8:], FirstOperation)
		order.PutUint32(reply[12:], uint32(n))
		if !bytes.Equal(sink.Bytes()[:16], reply[:]) || !bytes.Equal(sink.Bytes()[16:], payload) {
			t.Fatalf("corrupt %d-byte payload or header", n)
		}
	}
}
