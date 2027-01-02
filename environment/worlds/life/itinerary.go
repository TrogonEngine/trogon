package life

// Shared stations synchronize separately. Between intent changes, independent
// residents can replay a path suffix or wait without resolving the goal again.
const (
	replan byte = iota
	stay
	follow
	rest
	roam
)

func (t *Town) advancePerson(p *person, now, end uint64) {
	for now < end {
		if now < p.until {
			stop := min(end, p.until)
			switch p.action {
			case stay:
				now = stop
				continue
			case follow:
				p.walk(stop - now)
				if len(p.route) == 0 {
					p.action = stay
				}
				now = stop
				continue
			case roam:
				now += p.walk(stop - now)
				if len(p.route) == 0 {
					p.Wait, p.action = p.rest(), rest
				}
				continue
			case rest:
				pause := min(uint64(p.Wait), stop-now)
				p.Wait -= int(pause)
				now += pause
				if p.Wait == 0 {
					p.action = replan
				}
				continue
			}
		}
		boundary := p.nextChange(now, ^uint64(0))
		stop := min(end, boundary)
		t.travel(p, now, stop-now)
		if stop < boundary {
			p.prepare(t.opts.Roaming && p.shift(now).Place == "", boundary)
		}
		now = stop
	}
}

func (p *person) prepare(free bool, boundary uint64) {
	p.until = boundary
	switch {
	case p.stuck:
		p.action = stay
	case !free:
		if len(p.route) == 0 {
			p.action = stay
		} else {
			p.action = follow
		}
	case p.RoamRadius != 0:
		p.action = replan
	case p.Wait != 0:
		p.action = rest
	case len(p.route) != 0:
		p.action = roam
	default:
		p.action = replan
	}
}
