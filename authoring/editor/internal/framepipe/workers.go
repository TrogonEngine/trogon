package framepipe

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/trogonengine/trogon/authoring/editor/preview/control"
)

const (
	MaxWorkers        = 64
	maxReport         = 192 << 10
	Rebuild    uint32 = 1
	Limits     uint32 = 2
	SetSpeed   uint32 = 3
	maxSlow           = 16
)

// Commands are scoped to a particular process and accepted generation.
// Slot is one based. The all-zero command is an ordinary frame. SetSpeed has
// no slot: Resident is how many parts of a second make one of the game's.
type Command struct {
	Slot, Action, PID             uint32
	Generation, Resident, Virtual uint64
}

func (c Command) Matches(workers []control.Status) bool {
	if c.Slot == 0 || c.Slot > uint32(len(workers)) {
		return false
	}
	w := workers[c.Slot-1]
	if w.Generation != c.Generation || w.PID != c.PID || w.Building || w.Ready {
		return false
	}
	switch c.Action {
	case Rebuild:
		return c.Resident == 0 && c.Virtual == 0
	case Limits:
		return w.CanLimit && c.Virtual < math.MaxInt64 && (c.Virtual == 0 || c.Resident <= c.Virtual)
	}
	return false
}

func validID(id string) bool {
	return len(id) > 0 && len(id) <= 128 && strings.TrimSpace(id) == id && utf8.ValidString(id) && strings.IndexFunc(id, unicode.IsControl) < 0
}

func validWorkers(rows []control.Status) bool {
	if len(rows) > MaxWorkers {
		return false
	}
	seen := make(map[string]bool, len(rows))
	for _, s := range rows {
		if !validID(s.ID) || seen[s.ID] || len(s.Problem) > 256 || s.Build < 0 {
			return false
		}
		seen[s.ID] = true
	}
	return true
}

// Bound the length before allocating, including for an unrelated executable.
func readReport(r io.Reader) ([]control.Status, error) {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	if n > maxReport {
		return nil, ErrFrame
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	var rows []control.Status
	if json.Unmarshal(b, &rows) != nil || !validWorkers(rows) {
		return nil, ErrFrame
	}
	return rows, nil
}

func writeReport(w io.Writer, rows []control.Status) error {
	var b []byte
	if len(rows) > 0 {
		if !validWorkers(rows) {
			return ErrFrame
		}
		data, err := json.Marshal(rows)
		if err != nil || len(data) > maxReport {
			return ErrFrame
		}
		b = data
	}
	if err := binary.Write(w, binary.LittleEndian, uint32(len(b))); err != nil {
		return err
	}
	if len(b) > 0 {
		_, err := w.Write(b)
		return err
	}
	return nil
}

type registry struct {
	workers  []control.Worker
	rows     []control.Status
	problems []string
	slow     int // see SetSpeed
}

func register(workers []control.Worker) (*registry, error) {
	if len(workers) > MaxWorkers {
		return nil, ErrFrame
	}
	r := &registry{workers: workers, rows: make([]control.Status, len(workers)), problems: make([]string, len(workers))}
	for i, w := range workers {
		if w == nil {
			return nil, ErrFrame
		}
		r.rows[i].ID = w.ID()
	}
	if !validWorkers(r.rows) {
		return nil, ErrFrame
	}
	return r, nil
}

func (r *registry) execute(c Command) error {
	if c == (Command{}) {
		return nil
	}
	if c.Slot == 0 && c.Action == SetSpeed && c.Resident >= 1 && c.Resident <= maxSlow {
		r.slow = int(c.Resident)
		return nil
	}
	if c.Slot == 0 || c.Slot > uint32(len(r.workers)) {
		return ErrFrame
	}
	i := c.Slot - 1
	w := r.workers[i]
	id := r.rows[i].ID
	if w.ID() != id {
		return ErrFrame
	}
	r.rows[i] = w.PreviewStatus()
	r.rows[i].ID = id
	if !c.Matches(r.rows) {
		// A worker can fail or a background build can finish in transit.
		r.problems[i] = "Worker changed. Try again."
		return nil
	}
	r.problems[i] = ""
	if c.Action == Rebuild {
		w.Rebuild()
	} else if err := w.SetLimits(c.Resident, c.Virtual); err != nil {
		r.problems[i] = err.Error()
	}
	return nil
}

func (r *registry) report() []control.Status {
	for i, w := range r.workers {
		s := w.PreviewStatus()
		s.ID = r.rows[i].ID
		if s.Ready || s.Building || s.Generation != r.rows[i].Generation {
			r.problems[i] = ""
		}
		if r.problems[i] != "" {
			s.Problem = r.problems[i]
		}
		msg := strings.Join(strings.Fields(s.Problem), " ")
		if len(msg) > 256 {
			msg = msg[:256]
		}
		s.Problem = strings.ToValidUTF8(msg, "")
		r.rows[i] = s
	}
	return r.rows
}
