package rules

import "testing"

// Replay a full run, including falls, without timing the bot's own pathfinding.
func BenchmarkLanternReplay(b *testing.B) {
	l := Levels()[len(Levels())-1]
	game, err := New(l)
	if err != nil {
		b.Fatal(err)
	}
	var bot bot
	var inputs []Input
	for game.Ticks < 6*60*TickRate && !game.Won {
		in := bot.input(game)
		inputs = append(inputs, in)
		game.Step(in)
	}
	if !game.Won {
		b.Fatal("bot did not finish")
	}
	b.ReportAllocs()
	for b.Loop() {
		play, err := New(l)
		if err != nil {
			b.Fatal(err)
		}
		for _, in := range inputs {
			play.Step(in)
		}
		if !play.Won || play.Falls != game.Falls || play.Ticks != game.Ticks {
			b.Fatal("different replay")
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(len(inputs)), "ns/tick")
}
