package audioscan

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

type biquad struct {
	b0, b1, b2, a1, a2 float64
	z1, z2             float64
}

func (q *biquad) filter(x float64) float64 {
	y := q.b0*x + q.z1
	q.z1 = q.b1*x - q.a1*y + q.z2
	q.z2 = q.b2*x - q.a2*y
	return y
}

// Retune the BS.1770-5 Annex 1 reference sections via a bilinear frequency
// transformation. The reference coefficients are specified at 48 kHz.
func section(rate int, b0, b1, b2, a1, a2 float64) biquad {
	k := (48000 - float64(rate)) / (48000 + float64(rate))
	den := 1 + a1*k + a2*k*k
	return biquad{
		b0: (b0 + b1*k + b2*k*k) / den,
		b1: (2*k*(b0+b2) + b1*(1+k*k)) / den,
		b2: (b0*k*k + b1*k + b2) / den,
		a1: (2*k*(1+a2) + a1*(1+k*k)) / den,
		a2: (k*k + a1*k + a2) / den,
	}
}

// IntegratedLUFS measures mono and stereo programme loudness. Reject
// unmeasurable material instead of reporting a level for silence.
func IntegratedLUFS(c *audio.Clip) (float64, error) {
	if c == nil || c.Stream != nil {
		return 0, fmt.Errorf("expected a resident clip")
	}
	m, err := NewLoudnessMeter(c.Format)
	if err != nil {
		return 0, err
	}
	if err := m.Add(c.PCM); err != nil {
		return 0, err
	}
	return m.Integrated()
}

// LoudnessMeter retains filter history and one power value per complete
// 400 ms window at 100 ms intervals. It does not retain the decoded PCM.
type LoudnessMeter struct {
	format                 audio.Format
	filters                [2][2]biquad
	recent                 [4]float64
	power                  float64
	frames, segments, next int64
	blocks                 []float64
}

// NewLoudnessMeter initializes the K-weighting filters at the source rate.
func NewLoudnessMeter(f audio.Format) (*LoudnessMeter, error) {
	if f.Rate < 8000 || f.Rate > 384000 || f.Channels < 1 || f.Channels > 2 {
		return nil, fmt.Errorf("invalid clip format")
	}
	m := &LoudnessMeter{format: f}
	m.next = m.boundary(1)
	for i := range m.filters {
		m.filters[i][0] = section(f.Rate, 1.53512485958697, -2.69169618940638, 1.19839281085285, -1.69065929318241, .73248077421585)
		m.filters[i][1] = section(f.Rate, 1, -2, 1, -1.99004745483398, .99007225036621)
	}
	return m, nil
}

// Round absolute frame boundaries so fractional tenth-seconds cannot drift.
func (m *LoudnessMeter) boundary(i int64) int64 { return (i*int64(m.format.Rate) + 5) / 10 }

// Add consumes whole interleaved frames. A decode block can end anywhere
// within an analysis window. Discard the meter after an error.
func (m *LoudnessMeter) Add(pcm []float32) error {
	n := m.format.Channels
	if n == 0 || len(pcm)%n != 0 {
		return fmt.Errorf("invalid loudness frame layout")
	}
	for len(pcm) > 0 {
		for ch := range n {
			f := &m.filters[ch]
			x := float64(pcm[ch])
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return fmt.Errorf("invalid sample at frame %d", m.frames)
			}
			y := f[1].filter(f[0].filter(x))
			m.power += y * y
		}
		pcm = pcm[n:]
		m.frames++
		if m.frames != m.next {
			continue
		}
		m.recent[m.segments%4] = m.power
		m.power = 0
		m.segments++
		if m.segments >= 4 {
			sum := m.recent[0] + m.recent[1] + m.recent[2] + m.recent[3]
			m.blocks = append(m.blocks, sum/float64(m.frames-m.boundary(m.segments-4)))
		}
		m.next = m.boundary(m.segments + 1)
	}
	return nil
}

// Integrated returns gated programme loudness in LUFS for completed windows.
func (m *LoudnessMeter) Integrated() (float64, error) {
	blocks := m.blocks
	if len(blocks) == 0 {
		return 0, fmt.Errorf("need at least 400 ms of audio")
	}
	mean := func(gate float64) float64 {
		var sum float64
		n := 0
		for _, power := range blocks {
			if power > gate {
				sum += power
				n++
			}
		}
		return sum / float64(max(1, n))
	}
	absolute := math.Pow(10, (-70+.691)/10)
	power := mean(max(absolute, mean(absolute)/10))
	if power == 0 || math.IsInf(power, 0) || math.IsNaN(power) {
		return 0, fmt.Errorf("no measurable loudness above the gate")
	}
	return -.691 + 10*math.Log10(power), nil
}
