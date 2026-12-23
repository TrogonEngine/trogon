package relay

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"time"
)

// Binding requests contain only the RFC 8489 header. A response must come
// from the requested server and echo the cookie and 96-bit transaction ID.
func discover(socket net.PacketConn, server *net.UDPAddr) (netip.AddrPort, error) {
	req := [20]byte{0, 1, 0, 0, 0x21, 0x12, 0xa4, 0x42}
	rand.Read(req[8:])
	defer socket.SetReadDeadline(time.Time{})
	buf := make([]byte, 2048)
	for delay := 250 * time.Millisecond; delay <= 2*time.Second; delay *= 2 {
		if _, err := socket.WriteTo(req[:], server); err != nil {
			return netip.AddrPort{}, err
		}
		if err := socket.SetReadDeadline(time.Now().Add(delay)); err != nil {
			return netip.AddrPort{}, err
		}
		for {
			n, from, err := socket.ReadFrom(buf)
			if err != nil {
				if e, ok := err.(net.Error); ok && e.Timeout() {
					break
				}
				return netip.AddrPort{}, err
			}
			if from.String() != server.String() {
				continue
			}
			if addr, ok := bindingResponse(buf[:n], req); ok {
				return addr, nil
			}
		}
	}
	return netip.AddrPort{}, errors.New("relay: STUN binding timed out")
}

func bindingResponse(b []byte, req [20]byte) (netip.AddrPort, bool) {
	var mapped netip.AddrPort
	u16 := binary.BigEndian.Uint16
	if len(b) < 20 || u16(b) != 0x0101 || int(u16(b[2:])) != len(b)-20 || !bytes.Equal(b[4:20], req[4:]) {
		return mapped, false
	}
	for b = b[20:]; len(b) > 0; {
		if len(b) < 4 {
			return mapped, false
		}
		kind, size := u16(b), int(u16(b[2:]))
		padded := (size + 3) &^ 3
		if padded > len(b)-4 {
			return mapped, false
		}
		value := b[4 : 4+size]
		b = b[4+padded:]
		if kind != 0x0020 {
			continue
		} // XOR-MAPPED-ADDRESS
		if mapped.IsValid() || !(size == 8 && value[1] == 1 || size == 20 && value[1] == 2) {
			return mapped, false
		}
		port := u16(value[2:]) ^ u16(req[4:])
		var raw [16]byte
		for i, v := range value[4:] {
			raw[i] = v ^ req[4+i]
		}
		ip, ok := netip.AddrFromSlice(raw[:size-4])
		if !ok || port == 0 || ip.IsUnspecified() {
			return mapped, false
		}
		mapped = netip.AddrPortFrom(ip.Unmap(), port)
	}
	return mapped, mapped.IsValid()
}
