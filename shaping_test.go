package paku

import (
	"math"
	"testing"
)

// Compare folded Goertzel bins with a direct DFT, including zero padding.
func TestBandEnergy(t *testing.T) {
	for _, w := range [][]float64{monoWindow, stereoWindow} {
		for _, rate := range []int{44100, 48000} {
			for _, n := range []int{len(w), len(w)/2 + 7} {
				pcm := signal(n)
				got := bandEnergy(pcm, rate, w)
				var want bandPower
				for k := 0; k < len(w)/2; k++ {
					var re, im float64
					for i, x := range pcm {
						s, c := math.Sincos(2 * math.Pi * float64(i*k) / float64(len(w)))
						re += float64(x) * w[i] * c
						im += float64(x) * w[i] * s
					}
					e := re*re + im*im
					want.total += e
					if k*rate < 2000*len(w) {
						want.low += e
					}
					if k*rate >= 8000*len(w) {
						want.high += e
					}
				}
				tol := 1e-9 * want.total
				if math.Abs(got.low-want.low) > tol || math.Abs(got.high-want.high) > tol || math.Abs(got.total-want.total) > tol {
					t.Fatalf("%d Hz, %d/%d samples, got %+v, want %+v", rate, n, len(w), got, want)
				}
			}
		}
	}
}

func TestStereoShaping(t *testing.T) {
	tone := func(bin int) []int16 {
		a := make([]int16, group+len(stereoWindow))
		for i := range a {
			a[i] = int16(16000 * math.Sin(2*math.Pi*float64(i*bin)/float64(len(stereoWindow))))
		}
		return a
	}
	silent, low, high := tone(0), tone(4), tone(48)
	for _, rate := range []int{44100, 48000} {
		for _, tc := range []struct {
			left, right []int16
			want        shaping
		}{
			{silent, silent, 0},
			{low, silent, protectHigh},
			{silent, high, protectLow},
			{high, low, 0},
		} {
			got := stereoShaping([2][]int16{tc.left, tc.right}, rate)
			if tc.want == 0 && got == nil {
				continue
			}
			if len(got) != 2 || got[0] != tc.want || got[1] != tc.want {
				t.Fatalf("%d Hz got %v, want %d for both groups", rate, got, tc.want)
			}
		}
	}
	if stereoShaping([2][]int16{low, low}, 32000) != nil {
		t.Fatal("unexpected shaping at 32 kHz")
	}
}

// With a zero predictor and residual, the input itself is the error.
// Cross a block boundary to check both delay samples and signed division.
func TestHighFrequencyCost(t *testing.T) {
	pcm := []int16{32767, -32768, -30000, -303, 7, 34, 105}
	var prev, one, two, cost int64
	for _, x := range pcm {
		d := int64(x)
		one, two = d-3*two/4, one
		cost += referenceDistortion(d, prev, 3) + 8*one*one
		prev = d
	}
	var values [8]int32
	p := searchBlock([2]int32{}, pcm[:3], searchState{}, &values, 1, math.MaxInt64, 3, protectHigh)
	q := searchBlock([2]int32{}, pcm[3:], p.searchState, &values, 1, math.MaxInt64, 3, protectHigh)
	if p.cost+q.cost != cost || int64(q.filtered) != one || int64(q.previous) != two {
		t.Fatalf("got cost %d and history %d/%d, want %d and %d/%d", p.cost+q.cost, q.filtered, q.previous, cost, one, two)
	}
}
