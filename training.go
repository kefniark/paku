package paku

import "math"

// Long clips train on one pool of complete groups spread across the
// recording. For stereo, sample the interleaved source once for both modes.
func trainingPCM(pcm []int16, channels int) []int16 {
	if len(pcm) <= pool*channels {
		return pcm
	}
	stride := group * channels
	groups := len(pcm) / stride
	out := make([]int16, pool*channels)
	for i := range pool / group {
		start := int(int64(i)*int64(groups-1)/(pool/group-1)) * stride
		copy(out[i*stride:], pcm[start:start+stride])
	}
	return out
}

func fit(a []int16, rate int) model {
	m := model{rate: rate, bank: train(a)}
	m.setGains(m.fitGains(a))
	return m
}

// Compare stereo modes at 2.07 residual bits per sample on the same
// training groups. Only the winning mode encodes the full recording.
func fitStereo(a [2][]int16, rate int) ([2]model, float64) {
	models := [2]model{fit(a[0], rate), fit(a[1], rate)}
	left, right := models[0].plan(a[0], false), models[1].plan(a[1], false)
	k := int(float64(len(left.costs)-1) * .535)
	_, cost := split(&left, &right, 2*k)
	return models, cost
}

var pairs = bank{{0, 0}, {8192, 0}, {16384, -8192}, {15360, -7296}, {12288, -4352}, {7168, -4096}, {0, -6144}, {-8192, -4096}}

// Collect the normal equations for y = a*x1 + b*x2 on original PCM.
// Keep raw coding and the linear extrapolator available even for rare attacks.
type moments struct{ xx, xz, zz, xy, zy float64 }

func (m moments) fit(fallback [2]int32) [2]int32 {
	det := m.xx*m.zz - m.xz*m.xz
	if det <= 1e-12*m.xx*m.zz {
		return fallback
	}
	b := int32(math.Round(8192 * (m.xx*m.zy - m.xz*m.xy) / det))
	a := int32(math.Round(8192 * (m.zz*m.xy - m.xz*m.zy) / det))
	// Constrain the second-order recurrence to the stability triangle.
	b = min(8191, max(-8192, b))
	a = min(8192-b, max(b-8192, a))
	return [2]int32{a, b}
}

// Alternate nearest-predictor assignment and least-squares refitting.
// Iterate over PCM directly, keeping memory independent of asset duration.
func train(pcm []int16) bank {
	coeff := pairs
	for iter := 0; iter < 8; iter++ {
		var sums [8]moments
		for i := 2; i < len(pcm); {
			var m moments
			end := min(len(pcm), (i/block+1)*block)
			for ; i < end; i++ {
				x, z, y := float64(pcm[i-1]), float64(pcm[i-2]), float64(pcm[i])
				m.xx += x * x
				m.xz += x * z
				m.zz += z * z
				m.xy += x * y
				m.zy += z * y
			}
			best, idx := math.Inf(1), 0
			for j, p := range coeff {
				if j == 0 || j == 2 {
					continue
				}
				a, b := float64(p[0])/8192, float64(p[1])/8192
				cost := a*a*m.xx + 2*a*b*m.xz + b*b*m.zz - 2*(a*m.xy+b*m.zy)
				if cost < best {
					best, idx = cost, j
				}
			}
			s := &sums[idx]
			s.xx += m.xx
			s.xz += m.xz
			s.zz += m.zz
			s.xy += m.xy
			s.zy += m.zy
		}
		old := coeff
		for j, m := range sums {
			coeff[j] = m.fit(coeff[j])
		}
		if old == coeff {
			break
		}
	}
	return coeff
}

// Measure prediction against the source history for gain training
// and for ordering the predictor search.
func openLoop(raw []int16, f filter, pair [2]int32) (energy, peak float64) {
	for _, sample := range raw {
		d := float64(int32(sample) - f.predict(pair))
		f = f.next(int32(sample))
		energy += d * d
		peak = max(peak, math.Abs(d))
	}
	return energy, peak
}

func gainTargets(energy, peak float64, n int) [3]float64 {
	rms := math.Sqrt(energy / float64(n))
	return [3]float64{max(1.55*rms, peak*.66), max(.72*rms, peak/2.95), max(.39*rms, peak/7.2)}
}

// Estimate each width's gain distribution from the best open-loop predictor.
// Cluster log amplitudes without discarding quiet material.
func (m *model) fitGains(a []int16) [32]int {
	var scales [32]int
	var hist [3][225]float64
	for i := 0; i < len(a); i += block {
		end := min(i+block, len(a))
		start := history(a, i)
		best, peak := math.Inf(1), 0.
		for _, p := range m.bank {
			en, high := openLoop(a[i:end], start, p)
			if en < best {
				best, peak = en, high
			}
		}
		for w, x := range gainTargets(best, peak, end-i) {
			if x == 0 {
				continue
			}
			j := min(224, int(math.Round(16*math.Log2(max(x, 1)))))
			// Give quiet blocks an equal vote so the table covers fades.
			hist[w][j]++
		}
	}
	for w := range hist {
		type cluster struct{ x, n float64 }
		var list [225]cluster
		for j, h := range hist[w] {
			list[j] = cluster{float64(j), h + 0.00001}
		}
		start, end := gainBands[w], gainBands[w+1]
		for n := len(list); n > end-start; n-- {
			best, k := math.Inf(1), 0
			for i := 1; i < n; i++ {
				a, b := list[i-1], list[i]
				d := a.x - b.x
				if cost := d * d * a.n * b.n / (a.n + b.n); cost < best {
					best, k = cost, i
				}
			}
			a, b := list[k-1], list[k]
			list[k-1] = cluster{(a.x*a.n + b.x*b.n) / (a.n + b.n), a.n + b.n}
			copy(list[k:n-1], list[k+1:n])
		}
		for i := start; i < end; i++ {
			scales[i] = int(math.Round(math.Exp2(list[i-start].x / 16)))
		}
	}
	return scales
}

// Row zero is exact prediction. The other rows are split by code width.
var gainBands = [...]int{1, 9, 21, 32}
