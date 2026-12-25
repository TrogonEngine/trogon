package window

import (
	"errors"
	"math"
	"time"

	gogpu "github.com/trogonengine/platform"
	"github.com/trogonengine/platform/input"
)

// rumbler is the part of gogpu.App that runs the motors.
type rumbler interface {
	SetGamepadRumble(id input.GamepadID, low, high float32, d time.Duration) error
}

// motor follows which controller the player uses and runs its motors.
type motor struct {
	host    rumbler
	pads    []input.GamepadID // connected, in the order they came
	last    input.GamepadID   // used last, or the first to connect
	running input.GamepadID   // whose motors may be on
	failed  bool              // the first failure was logged
}

// Vibrate implements [platform.Vibrator]. It needs [Config.Vibration].
func (p *Plugin) Vibrate(strong, weak float32, d time.Duration) {
	if err := p.motor.vibrate(strong, weak, d); err != nil && !p.motor.failed {
		p.motor.failed = true
		p.log.Warn("window: the controller does not vibrate", "err", err)
	}
}

func (p *Plugin) bindVibration() {
	p.motor = motor{}
	if p.cfg.Vibration {
		p.motor.host = p.gp
		p.gp.OnGamepad(p.motor.event)
	}
}

// used is how far a stick or a trigger moves before its controller counts as
// the one in use: a worn stick at rest does not take the vibration.
const used = 0.5

func (m *motor) event(e input.GamepadEvent) {
	switch e.Kind {
	case input.GamepadConnected:
		m.pads = append(m.pads, e.ID)
		if m.last == 0 {
			m.last = e.ID
		}
	case input.GamepadDisconnected:
		kept := m.pads[:0]
		for _, id := range m.pads {
			if id != e.ID {
				kept = append(kept, id)
			}
		}
		m.pads = kept
		if m.running == e.ID {
			m.running = 0
		}
		if m.last == e.ID {
			m.last = 0
			if len(kept) > 0 {
				m.last = kept[0]
			}
		}
	case input.GamepadButtonDown:
		m.last = e.ID
	case input.GamepadAxisMotion:
		if math.Abs(float64(e.Value)) > used {
			m.last = e.ID
		}
	}
}

func (m *motor) vibrate(strong, weak float32, d time.Duration) error {
	if m.host == nil {
		return nil
	}
	on := (strong > 0 || weak > 0) && d > 0
	var errs [2]error
	if m.running != 0 && (!on || m.running != m.last) {
		errs[0] = m.host.SetGamepadRumble(m.running, 0, 0, 0)
		m.running = 0
	}
	if on && m.last != 0 {
		if errs[1] = m.host.SetGamepadRumble(m.last, strong, weak, d); errs[1] == nil {
			m.running = m.last
		}
	}
	for i, err := range errs {
		// Not every controller has motors, and one can go away at any time.
		if errors.Is(err, gogpu.ErrGamepadNoRumble) || errors.Is(err, gogpu.ErrGamepadNotConnected) || errors.Is(err, gogpu.ErrGamepadsDisabled) {
			errs[i] = nil
		}
	}
	return errors.Join(errs[:]...)
}
