package sea

import (
	"math"

	"github.com/kefniark/paku/bench/internal/lms"
)

// Encode applies the SEA v1 reference CBR search to interleaved PCM16.
// The last chunk stores exactly the required scale and residual bytes.
func Encode(pcm []int16, rate, channels int) ([]byte, error) {
	if channels < 1 || channels > 2 || len(pcm) == 0 || len(pcm)%channels != 0 || uint64(len(pcm)/channels) > math.MaxUint32 || rate < 1 || uint64(rate) > math.MaxUint32 {
		return nil, errFormat
	}
	frames := len(pcm) / channels
	data := make([]byte, fileBytes(frames, channels))
	copy(data, "seac\x01")
	data[5] = byte(channels)
	le.PutUint16(data[6:], uint16(chunkBytes(min(frames, chunk), channels)))
	le.PutUint16(data[8:], chunk)
	le.PutUint32(data[10:], uint32(rate))
	le.PutUint32(data[14:], uint32(frames))

	var filters [2]lms.State
	var prev [2]int
	for c := range filters {
		filters[c].Weights = [4]int32{0, 0, -8192, 16384}
	}
	p := data[header:]
	for len(pcm) > 0 {
		n := min(chunk, len(pcm)/channels)
		copy(p, chunkTag)
		for c := 0; c < channels; c++ {
			s := &filters[c]
			checkpoint := p[4+16*c:]
			for i, h := range s.History {
				le.PutUint16(checkpoint[2*i:], uint16(h))
				s.Weights[i] = int32(int16(s.Weights[i]))
				le.PutUint16(checkpoint[8+2*i:], uint16(s.Weights[i]))
			}
		}
		scales := p[4+16*channels:]
		codes := scales[scaleBytes(n, channels):]
		for start := 0; start < n; start += span {
			end := min(n, start+span)
			for c := 0; c < channels; c++ {
				best := choose(pcm[start*channels+c:end*channels], channels, filters[c], prev[c])
				if best.cost == math.MaxInt64 {
					return nil, errFormat
				}
				filters[c], prev[c] = best.filter, best.scale
				idx := start/span*channels + c
				scales[idx/2] |= byte(best.scale) << (4 - 4*(idx&1))
				for i := start; i < end; i++ {
					bit := (i*channels + c) * 3
					pair := uint16(best.codes[i-start]) << (13 - (bit & 7))
					codes[bit/8] |= byte(pair >> 8)
					if bit&7 > 5 {
						codes[bit/8+1] |= byte(pair)
					}
				}
			}
		}
		p = p[chunkBytes(n, channels):]
		pcm = pcm[n*channels:]
	}
	return data, nil
}

type path struct {
	filter lms.State
	codes  [span]byte
	scale  int
	cost   int64
}

func penalty(s *lms.State) int64 {
	var sum int64
	for _, w := range s.Weights {
		sum += int64(w) * int64(w)
	}
	excess := max(0, (sum>>18)-0x8ff)
	return excess * excess
}

func choose(samples []int16, stride int, start lms.State, previous int) path {
	best := path{cost: math.MaxInt64}
candidate:
	for j := range gains {
		scale := (previous + j) & 15
		p := path{scale: scale, filter: start}
		reciprocal := int64(65536 / gains[scale])
		for k := 0; k < len(samples); k += stride {
			var dot int64
			for i, w := range p.filter.Weights {
				dot += int64(w) * int64(p.filter.History[i])
			}
			if dot < math.MinInt32 || dot > math.MaxInt32 {
				continue candidate
			}
			pred := int32(dot) >> 13
			diff := int32(samples[k]) - pred
			scaled := (int64(diff)*reciprocal + 32768) >> 16
			// Magnitude codes repeat twice. Small negative residuals always
			// take the negative branch even when scaling rounds them to zero.
			code := byte(min(3, max(scaled, -scaled)/2)) * 2
			if diff < 0 {
				code++
			}
			r := residuals[scale][code]
			x := lms.Clamp(pred + r)
			d := int64(samples[k]) - int64(x)
			p.cost += d*d + penalty(&p.filter)
			if p.cost >= best.cost {
				continue candidate
			}
			p.filter.Update(x, r)
			p.codes[k/stride] = code
		}
		best = p
	}
	return best
}
