// Package lms provides the same four-tap arithmetic to both benchmark readers.
package lms

type State struct{ History, Weights [4]int32 }

func (s *State) Predict() int32 {
	h, w := &s.History, &s.Weights
	return (h[0]*w[0] + h[1]*w[1] + h[2]*w[2] + h[3]*w[3]) >> 13
}

func (s *State) Update(x, r int32) {
	delta := r >> 4
	for j, h := range s.History {
		if h < 0 {
			s.Weights[j] -= delta
		} else {
			s.Weights[j] += delta
		}
	}
	s.History = [4]int32{s.History[1], s.History[2], s.History[3], x}
}

func Clamp(x int32) int32 { return max(-32768, min(32767, x)) }

// Table expands the two codecs' different static scales at package initialization.
func Table(gains [16]int32) (table [16][8]int32) {
	for i, scale := range gains {
		for j, n := range [...]int32{3, 10, 18, 28} {
			v := (scale*n + 2) / 4
			table[i][2*j], table[i][2*j+1] = v, -v
		}
	}
	return
}
