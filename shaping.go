package paku

import "math"

// The value is the weight of the extra squared error in the final search.
// Zero keeps just the usual lag-one tilt.
type shaping uint8

const (
	protectLow  shaping = 4
	protectHigh shaping = 8
)

func (s *searchState) feedback(shape shaping) int32 {
	if shape == protectHigh {
		// Negative feedback at lag two emphasizes errors near rate/4.
		return -3 * s.previous / 4
	}
	return 7 * s.filtered / 8
}

type bandPower struct {
	low, high, total float64
}

func (p *bandPower) add(v bandPower) {
	p.low += v.low
	p.high += v.high
	p.total += v.total
}

// Mono protects individual bright groups. A bright attack or very
// little energy below 2 kHz can also qualify the whole clip.
func monoShaping(pcm []int16, rate int) []shaping {
	n := (len(pcm) + group - 1) / group
	energies := make([]bandPower, n)
	parallelSearch(n, func(i int) {
		energies[i] = bandEnergy(pcm[i*group:min((i+1)*group, len(pcm))], rate, monoWindow)
	})
	shapes := make([]shaping, n)
	var sum bandPower
	for _, e := range energies {
		sum.add(e)
	}
	all := 2*sum.high > sum.total || (1000*sum.low < sum.total && 10*sum.high >= sum.total)
	for i, e := range energies {
		if all || 2*e.high > e.total {
			shapes[i] = protectLow
		}
	}
	return shapes
}

// Choose one filter for both coded channels over this allocation pool.
// A quiet band can expose noise even when the other band is very loud.
func stereoShaping(a [2][]int16, rate int) []shaping {
	if rate != 44100 && rate != 48000 {
		return nil
	}
	n := (len(a[0]) + group - 1) / group
	var energies [pool / group]bandPower
	parallelSearch(n, func(g int) {
		end := min((g+1)*group, len(a[0]))
		for _, x := range a {
			for i := g * group; i < end; i += len(stereoWindow) {
				energies[g].add(bandEnergy(x[i:min(i+len(stereoWindow), end)], rate, stereoWindow))
			}
		}
	})
	var sum bandPower
	for _, e := range energies[:n] {
		sum.add(e)
	}
	var shape shaping
	switch {
	case 100*sum.low < sum.total && 10*sum.high >= sum.total:
		shape = protectLow
	case 10000*sum.high < sum.total:
		shape = protectHigh
	default:
		return nil
	}
	shapes := make([]shaping, n)
	for i := range shapes {
		shapes[i] = shape
	}
	return shapes
}

// Shorter windows keep the stereo analysis cheap. Five fit each group.
var monoWindow = hann(group)
var stereoWindow = hann(group / 5)

func hann(n int) []float64 {
	w := make([]float64, n)
	for i := range w {
		w[i] = .5 - .5*math.Cos(2*math.Pi*float64(i)/float64(n-1))
	}
	return w
}

// Sum the bins below 2 and 8 kHz. Parseval gives the total energy
// excluding Nyquist, so the higher bins need no separate calculation.
func bandEnergy(a []int16, rate int, window []float64) bandPower {
	var x [group]float64
	n := len(window)
	var sum, dc, ny float64
	for j, sample := range a {
		v := float64(sample) * window[j]
		x[j] = v
		sum += v * v
		dc += v
		if j%2 == 0 {
			ny += v
		} else {
			ny -= v
		}
	}
	// The second half is half a cycle away for odd bins and in phase
	// for even bins. Fold it into the first before the Goertzel loop.
	even, odd := x[:n/2], x[n/2:n]
	for j, v := range even {
		even[j], odd[j] = v+odd[j], v-odd[j]
	}
	total := (float64(n)*sum + dc*dc - ny*ny) / 2
	below8k := dc * dc
	below2k := below8k
	for k := 1; k*rate < 8000*n; k++ {
		samples := even
		if k%2 != 0 {
			samples = odd
		}
		c := 2 * math.Cos(2*math.Pi*float64(k)/float64(n))
		var u, v float64
		for _, sample := range samples {
			u, v = sample+c*u-v, u
		}
		below8k += u*u + v*v - c*u*v
		if k*rate < 2000*n {
			below2k = below8k
		}
	}
	return bandPower{below2k, total - below8k, total}
}
