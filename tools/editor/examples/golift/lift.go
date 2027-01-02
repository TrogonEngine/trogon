// Package golift defines the entire lift scene and its tests in Go.
package golift

import "github.com/trogonengine/trogon/foundation/core/gameplay/code"

func Scene() *code.Scene {
	const (
		channel = 2
		ground  = 0.1
		top     = 2.4
	)
	s := code.New("Lift controls")
	button := s.Entity("Switch").At(-1.25, .85, .3).Size(.8, .35, .8)
	button.Do(code.If(code.Interact(), code.Send(channel)))

	toggle := code.If(code.Signal(channel), code.Toggle())
	lift := s.Entity("Lift").At(.45, ground, 0).Size(3.6, .4, 3.2)
	lift.Do(toggle,
		code.If(code.Flag(), code.Approach(code.Y, top, .05)).
			Else(code.Approach(code.Y, ground, .025)),
	)

	lamp := s.Entity("Lamp").At(.45, 2.5, -.65).Size(.7, .5, .7).PointLight(7, 5)
	lamp.Do(toggle, code.If(code.Flag(), code.Light(2)).Else(code.Light(7)))

	s.Entity("Pedestal").At(-1.25, .38, .3).Size(.6, 1.52, .6)
	s.Entity("Guide rail").At(.45, 1.3, -1.05).Size(.5, 5.2, .5)
	s.Entity("Base").At(0, -.1, 0).Size(7.5, .4, 5.5)

	trip := s.Test("Round trip")
	trip.At(1).Interact(button).Sent(button, channel).Pending(lift, channel)
	trip.At(2).Received(lift, channel).Position(lift, code.Y, .15).Intensity(lamp, 2)
	trip.At(64).Position(lift, code.Y, top)
	trip.At(65).Interact(button).Sent(button, channel)
	trip.At(66).Flag(lift, false).Intensity(lamp, 7)
	trip.At(128).Position(lift, code.Y, .825)
	trip.At(160).Position(lift, code.Y, ground)

	local := s.Test("Direct signal")
	local.At(1).Signal(lift, channel).Flag(lift, true).Intensity(lamp, 7).Sent(button)
	local.At(2).Received(lift).Position(lift, code.Y, .2)
	return s
}
