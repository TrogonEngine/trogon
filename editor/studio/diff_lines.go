package studio

import "strings"

const (
	maxDiffRows  = 500
	maxDiffCells = 4 << 20 // of the table; above it a whole block changed
	diffContext  = 2       // lines around a change
)

// diffLine is a line of a comparison: '-' only in the old text, '+' only in
// the new one, ' ' in both, and 0 for lines left out.
type diffLine struct {
	kind rune
	text string
}

func splitLines(b []byte) []string {
	text := strings.ReplaceAll(strings.TrimSuffix(string(b), "\n"), "\r\n", "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// diffLines compares two texts, with a few equal lines around each change.
func diffLines(a, b []string) []diffLine {
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	var all []diffLine
	add := func(kind rune, lines []string) {
		for _, l := range lines {
			all = append(all, diffLine{kind, l})
		}
	}
	add(' ', a[:head])
	x, y := a[head:len(a)-tail], b[head:len(b)-tail]
	if (len(x)+1)*(len(y)+1) > maxDiffCells {
		add('-', x)
		add('+', y)
	} else {
		w := len(y) + 1
		common := make([]int32, (len(x)+1)*w)
		for i := len(x) - 1; i >= 0; i-- {
			for j := len(y) - 1; j >= 0; j-- {
				if x[i] == y[j] {
					common[i*w+j] = common[(i+1)*w+j+1] + 1
				} else {
					common[i*w+j] = max(common[(i+1)*w+j], common[i*w+j+1])
				}
			}
		}
		for i, j := 0, 0; i < len(x) || j < len(y); {
			switch {
			case i < len(x) && j < len(y) && x[i] == y[j]:
				add(' ', x[i:i+1])
				i++
				j++
			case j == len(y) || i < len(x) && common[(i+1)*w+j] >= common[i*w+j+1]:
				add('-', x[i:i+1])
				i++
			default:
				add('+', y[j:j+1])
				j++
			}
		}
	}
	add(' ', a[len(a)-tail:])

	near := make([]bool, len(all))
	for i, l := range all {
		if l.kind != ' ' {
			for k := max(0, i-diffContext); k < min(len(all), i+diffContext+1); k++ {
				near[k] = true
			}
		}
	}
	var out []diffLine
	for i, l := range all {
		if near[i] {
			out = append(out, l)
		} else if len(out) > 0 && out[len(out)-1].kind != 0 {
			out = append(out, diffLine{})
		}
	}
	if n := len(out); n > 0 && out[n-1].kind == 0 {
		out = out[:n-1]
	}
	return out
}
