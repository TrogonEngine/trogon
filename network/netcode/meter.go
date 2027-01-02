package netcode

import "time"

const (
	sentTimes   = 1024             // how many sending times are remembered
	bestRTTSpan = 30 * time.Second // how long a best round trip is believed
	lossSpan    = 64               // packets in one loss sample
)

// linkMeter estimates round trip time and loss from the packet
// acknowledgements: the newest counter received, how long it was held, and
// how many packets were received in all.
type linkMeter struct {
	sentAt [sentTimes]time.Duration
	newest uint64 // newest counter acknowledged

	sampled      bool
	srtt, rttvar time.Duration // RFC 6298
	low, lowPrev time.Duration // best of this span and of the one before
	lowSince     time.Duration
	recent       time.Duration // best since takeRecent, 0 for none

	loss         float64
	lossNewest   uint64
	lossReceived uint64
}

func (m *linkMeter) onSend(counter uint64, now time.Duration) { m.sentAt[counter%sentTimes] = now }

// onAck takes an acknowledgement that names no counter past sent.
func (m *linkMeter) onAck(now time.Duration, sent uint64, p *payload) {
	if p.newest <= m.newest {
		return
	}
	m.newest = p.newest
	if sent-p.newest < sentTimes {
		rtt := now - m.sentAt[p.newest%sentTimes]
		if held := time.Duration(p.delay) * delayUnit; held <= rtt {
			rtt -= held
		}
		m.sample(now, rtt)
	}
	// Late packets may make received grow faster than newest for a while.
	if span := p.newest - m.lossNewest; span >= lossSpan && p.received >= m.lossReceived {
		got := min(p.received-m.lossReceived, span)
		m.loss += (1 - float64(got)/float64(span) - m.loss) / 4
		m.lossNewest, m.lossReceived = p.newest, p.received
	}
}

func (m *linkMeter) sample(now, rtt time.Duration) {
	if m.recent == 0 || rtt < m.recent {
		m.recent = rtt
	}
	if !m.sampled {
		m.sampled = true
		m.srtt, m.rttvar = rtt, rtt/2
		m.low, m.lowPrev, m.lowSince = rtt, rtt, now
		return
	}
	m.rttvar += ((m.srtt - rtt).Abs() - m.rttvar) / 4
	m.srtt += (rtt - m.srtt) / 8
	if now-m.lowSince >= bestRTTSpan {
		m.lowPrev, m.low, m.lowSince = m.low, rtt, now
	}
	m.low = min(m.low, rtt)
}

func (m *linkMeter) best() time.Duration { return min(m.low, m.lowPrev) }

// takeRecent returns the best round trip since the last call. Jitter does
// not move it much; a queue does.
func (m *linkMeter) takeRecent() time.Duration {
	if m.recent == 0 {
		return m.best()
	}
	rtt := m.recent
	m.recent = 0
	return rtt
}

// timeout is how long to wait for an acknowledgement. The peer answers on
// its next frame, hence the fixed part.
func (m *linkMeter) timeout() time.Duration {
	if !m.sampled {
		return 500 * time.Millisecond
	}
	return m.srtt + 4*m.rttvar + 25*time.Millisecond
}

// overdue is how long until a command without acknowledgement is sent again
// in a packet of its own: sooner than timeout, as a late command costs the
// game more than the bytes cost the link.
func (m *linkMeter) overdue() time.Duration {
	if !m.sampled {
		return 100 * time.Millisecond
	}
	return m.srtt + m.rttvar + 25*time.Millisecond
}
