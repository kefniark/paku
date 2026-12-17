package suite

import (
	"encoding/binary"
	"math"
)

// localMetrics compares aligned PCM outside the timed playback passes.
// Scan 20 ms windows every 10 ms, including the final tail even when it
// falls between hops. Short effects use their entire duration.
func (r *Row) localMetrics(ref []byte, decoded []int16) {
	r.WorstSNR, r.SNRMS, r.SNRChannel, r.StereoDelta = nil, 0, 0, nil
	source := func(i int) float64 {
		return float64(int16(binary.LittleEndian.Uint16(ref[2*i:])))
	}
	window := min(r.Frames, max(1, r.Rate/50))
	hop := max(1, r.Rate/100)
	last := r.Frames - window
	// Only score channels with at least −60 dBFS RMS in the source.
	const minPower = 32768 * 32768 * 1e-6
	worst := math.Inf(1)
	for start := 0; ; start = min(start+hop, last) {
		for ch := range r.Channels {
			var signal, noise float64
			for i := start*r.Channels + ch; i < (start+window)*r.Channels; i += r.Channels {
				x := source(i)
				d := x - float64(decoded[i])
				signal += x * x
				noise += d * d
			}
			if signal < minPower*float64(window) || noise == 0 {
				continue
			}
			if ratio := signal / noise; ratio < worst {
				worst = ratio
				r.SNRMS = 1000 * float64(start) / float64(r.Rate)
				r.SNRChannel = ch + 1
			}
		}
		if start == last {
			break
		}
	}
	if r.SNRChannel != 0 {
		db := 10 * math.Log10(worst)
		r.WorstSNR = &db
	}
	if r.Channels == 2 {
		before, beforeOK := stereoRatio(r.Frames, source)
		after, afterOK := stereoRatio(r.Frames, func(i int) float64 { return float64(decoded[i]) })
		if beforeOK && afterOK {
			delta := after - before
			r.StereoDelta = &delta
		}
	}
}

// stereoRatio measures whole-clip side energy relative to mid energy.
// Floor the weaker component 40 dB below the stronger to keep tiny
// changes near mono or opposite polarity from dominating the comparison.
func stereoRatio(frames int, sample func(int) float64) (float64, bool) {
	var mid, side float64
	for i := 0; i < frames*2; i += 2 {
		l, r := sample(i), sample(i+1)
		mid += (l + r) * (l + r)
		side += (l - r) * (l - r)
	}
	floor := max(mid, side) * 1e-4
	if floor == 0 {
		return 0, false
	}
	return 10 * math.Log10(max(side, floor)/max(mid, floor)), true
}
