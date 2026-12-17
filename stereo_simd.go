//go:build goexperiment.simd

package paku

import "simd"

// midSideVectors converts whole vectors in place and returns the number
// of frames converted. Read handles the tail and interleaves both channels.
func midSideVectors(mid, side []int16) int {
	// Use the scalar loop when Go emulates vectors.
	if simd.Emulated() {
		return 0
	}
	width := simd.Int16s{}.Len()
	n := 0
	for ; n+width <= len(mid); n += width {
		m, s := simd.LoadInt16s(mid[n:]), simd.LoadInt16s(side[n:])
		m.AddSaturated(s).Store(mid[n:])
		m.SubSaturated(s).Store(side[n:])
	}
	return n
}
