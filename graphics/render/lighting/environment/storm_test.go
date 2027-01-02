package environment

import (
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

func TestStorm(t *testing.T) {
	s := Storm{Seed: 7, PerMinute: 20, Center: mgl32.Vec3{1000, 1200, 0}, Radius: 3000, InCloud: .5, Ground: func(x, z float32) float32 { return 12 }}
	n, inside := 0, 0
	var times []float64
	s.Between(0, 600, func(at float64, k weather.Strike) {
		n++
		times = append(times, at)
		if k.NoBolt {
			inside++
		} else if k.To[1] != 12 {
			t.Errorf("it hits %v", k.To)
		}
		if !k.Valid() || k.From.Sub(mgl32.Vec3{1000, k.From[1], 0}).Len() > 3000 {
			t.Errorf("%+v", k)
		}
	})
	if n != 200 || inside < 70 || inside > 130 {
		t.Errorf("%d strikes in ten minutes, %d in the clouds", n, inside)
	}
	// Cut up, the time gives the same strikes, and those seen at a time
	// have the age that they should.
	var again []float64
	for i := range 6000 {
		s.Between(float64(i)/10, float64(i+1)/10, func(at float64, _ weather.Strike) { again = append(again, at) })
	}
	if !reflect.DeepEqual(times, again) {
		t.Error("frames of a tenth of a second give other strikes")
	}
	if got := s.Append(nil, times[3]+.1); len(got) == 0 {
		t.Error("nothing to see")
	} else if a := got[0].Age; a < .09 || a > .11 {
		t.Errorf("age %v", a)
	}
	dry := weather.CloudCover{Map: weather.NewCloudMap(4, 4)}
	s.Clouds = func(float64) weather.CloudCover { return dry }
	s.Between(0, 600, func(float64, weather.Strike) { t.Fatal("lightning without rain") })
}

// While a strike is seen, it stays where it is, though the wind carries the
// rain on, and it is where Between told the game.
func TestStormDrift(t *testing.T) {
	m := weather.NewCloudMap(64, 64)
	for i := range 12 {
		m.Paint(float32(i*37%64)/64, float32(i*23%64)/64, .08, weather.CloudTexel{Coverage: 1, Type: .66, Height: 1, Rain: 1}, 1)
	}
	s := Storm{Seed: 7, PerMinute: 20, Center: mgl32.Vec3{0, 1200, 0}, Radius: 5000}
	s.Clouds = func(seconds float64) weather.CloudCover {
		return weather.CloudCover{Map: m, Repeat: true, Size: mgl32.Vec2{16000, 16000}, Offset: mgl32.Vec2{float32(15 * seconds)}}
	}
	want := map[uint32]weather.Strike{}
	const minutes, rate = 20, 30
	s.Between(-strikeLasts, 60*minutes+1, func(at float64, k weather.Strike) {
		want[k.Seed] = k
		if c := s.Clouds(at); c.At(k.From[0], k.From[2]).Rain <= .15 {
			t.Errorf("strike %d at %.1f s starts where it does not rain", k.Seed, at)
		}
	})
	seen := map[uint32]bool{}
	var list []weather.Strike
	for f := range 60 * minutes * rate {
		list = s.Append(list[:0], float64(f)/rate)
		for _, k := range list {
			if o, ok := want[k.Seed]; !ok || k.From != o.From || k.To != o.To {
				t.Fatalf("strike %d at age %.2f s goes from %v, and was triggered at %v", k.Seed, k.Age, k.From, o.From)
			}
			seen[k.Seed] = true
		}
	}
	if len(seen) < 100 {
		t.Errorf("only %d strikes", len(seen))
	}
}
