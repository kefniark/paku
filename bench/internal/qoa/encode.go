package qoa

import (
	"math"

	"github.com/kefniark/paku/bench/internal/lms"
)

// Mode controls encoder effort. Both modes emit standard QOA slices.
type Mode uint8

const (
	Greedy Mode = iota // one residual sequence per scale
	Search             // retain several sequences per scale
)

// Encode builds a complete QOA file from interleaved PCM16.
func Encode(pcm []int16, rate, channels int, mode Mode) ([]byte, error) {
	if channels < 1 || channels > 2 || len(pcm) == 0 || len(pcm)%channels != 0 ||
		uint64(len(pcm)/channels) > math.MaxUint32 || rate < 1 || rate > 0xffffff || (mode != Greedy && mode != Search) {
		return nil, errFormat
	}
	frames := len(pcm) / channels
	size := 8 + frames/chunk*chunkBytes(chunk, channels)
	if tail := frames % chunk; tail > 0 {
		size += chunkBytes(tail, channels)
	}
	data := make([]byte, size)
	copy(data, "qoaf")
	be.PutUint32(data[4:], uint32(frames))
	var states [2]lms.State
	for c := range states {
		states[c].Weights = [4]int32{0, 0, -8192, 16384}
	}
	p := data[8:]
	for len(pcm) > 0 {
		n := min(chunk, len(pcm)/channels)
		be.PutUint32(p, uint32(channels)<<24|uint32(rate))
		be.PutUint16(p[4:], uint16(n))
		be.PutUint16(p[6:], uint16(chunkBytes(n, channels)))
		p = p[8:]
		for c := range channels {
			s := &states[c]
			for j, h := range s.History {
				be.PutUint16(p[2*j:], uint16(h))
				// Continue from the signed 16-bit checkpoint that the decoder reads.
				s.Weights[j] = int32(int16(s.Weights[j]))
				be.PutUint16(p[8+2*j:], uint16(s.Weights[j]))
			}
			p = p[16:]
		}
		for start := 0; start < n; start += span {
			end := min(n, start+span)
			for c := range channels {
				samples := pcm[start*channels+c : end*channels]
				best := greedy(states[c], samples, channels)
				if mode == Search {
					best = search(states[c], samples, channels, best)
				}
				states[c] = best.state
				be.PutUint64(p, best.word)
				p = p[sliceBytes:]
			}
		}
		pcm = pcm[n*channels:]
	}
	return data, nil
}

type path struct {
	state lms.State
	word  uint64
	cost  int64
}

func square(x int64) int64 { return x * x }

// QOA's reference encoder discourages unstable predictors. Widen the
// arithmetic so large weights cannot wrap into a cheap score.
func penalty(s *lms.State) int64 {
	var energy int64
	for _, w := range s.Weights {
		energy += square(int64(w))
	}
	return square(max(0, (energy>>18)-0x8ff))
}

// Match the reference encoder's quantization thresholds. The reciprocal
// product is widened for large residuals at the smallest scales.
func quantize(diff, recip int32) uint64 {
	n := (int64(diff)*int64(recip) + 32768) >> 16
	if n == 0 && diff < 0 {
		return 1
	}
	codes := [...]uint64{7, 5, 5, 3, 3, 1, 0, 0, 2, 2, 4, 4, 6}
	return codes[min(6, max(-6, n))+6]
}

func greedy(start lms.State, pcm []int16, stride int) path {
	best := path{cost: 1<<63 - 1}
scalesLoop:
	for sf, scale := range scales {
		p := path{state: start, word: uint64(sf) << 60}
		recip := (65535 + scale) / scale
		shift := 57
		for i := 0; i < len(pcm); i += stride {
			target := int32(pcm[i])
			pred := p.state.Predict()
			code := quantize(target-pred, recip)
			r := residuals[sf][code]
			sample := lms.Clamp(pred + r)
			p.cost += square(int64(target-sample)) + penalty(&p.state)
			if p.cost >= best.cost {
				continue scalesLoop
			}
			p.state.Update(sample, r)
			p.word |= code << shift
			shift -= 3
		}
		best = p
	}
	return best
}

// Beam search scores reconstructed PCM, so a slightly worse sample can win
// if it sets up a better prediction later. Never read beyond this slice.
func search(start lms.State, pcm []int16, stride int, best path) path {
	const width = 4
	var a, b [width]path
scalesLoop:
	for sf := range residuals {
		cur, next := &a, &b
		cur[0] = path{state: start, word: uint64(sf) << 60}
		count, shift := 1, 57
		for i := 0; i < len(pcm); i += stride {
			n := 0
			for j := 0; j < count; j++ {
				p := &cur[j]
				base := p.cost + penalty(&p.state)
				pred := p.state.Predict()
				for code, v := range residuals[sf] {
					sample := lms.Clamp(pred + v)
					cost := base + square(int64(int32(pcm[i])-sample))
					if cost >= best.cost || (n == width && cost >= next[width-1].cost) {
						continue
					}
					// Insertion into a tiny sorted list avoids a heap or per-step sort.
					k := min(n, width-1)
					for k > 0 && next[k-1].cost > cost {
						next[k] = next[k-1]
						k--
					}
					next[k] = path{state: p.state, word: p.word | uint64(code)<<shift, cost: cost}
					next[k].state.Update(sample, v)
					n = min(width, n+1)
				}
			}
			if n == 0 {
				continue scalesLoop
			}
			cur, next = next, cur
			count = n
			shift -= 3
		}
		best = cur[0]
	}
	return best
}
