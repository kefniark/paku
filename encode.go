package paku

import "slices"

// Cap the offline allocation problem and gain training independently of
// clip length. Pool boundaries are ordinary predictor restart boundaries.
const pool = 50 * group

type model struct {
	hasBright bool
	rate      int
	bank      bank
	gains     [32]int
	values    [32][8]int32
}

func (m *model) setGains(gains [32]int) {
	m.gains = gains
	for i, g := range gains {
		m.values[i] = levels(int32(g))
	}
}

func (m *model) header(n int) []byte {
	h := make([]byte, headerSize)
	copy(h, signature)
	le.PutUint32(h[8:], uint32(m.rate))
	le.PutUint32(h[12:], uint32(n))
	for i, p := range m.bank {
		for j, w := range p {
			le.PutUint16(h[16+i*4+j*2:], uint16(w))
		}
	}
	for i, g := range m.gains[1:] {
		le.PutUint16(h[gainOffset+i*2:], uint16(g))
	}
	return h
}

// budget counts six-byte upgrades after reserving the minimum packet.
// Target 70% of the complete QOA file, including frame and channel headers.
func budget(n, channels int) int {
	frames := (n + 5119) / 5120
	slices := (n + 19) / 20
	blocks := (n + block - 1) / block
	qoaBytes := 8 + (8+16*channels)*frames + 8*channels*slices
	minBytes := (headerSize+4*((n+group-1)/group)+(1+unitBytes)*blocks)*channels + 4*(channels-1)
	available := int(int64(qoaBytes)*7/10) - minBytes
	return max(0, available/unitBytes)
}

// Round cumulative shares down so all pools together receive exactly the
// file budget, including the padded last block.
func poolShare(units, frames, start int) int {
	blocks := (frames + block - 1) / block
	end := min(start/block+pool/block, blocks)
	return int(int64(units)*int64(end)/int64(blocks) - int64(units)*int64(start/block)/int64(blocks))
}

// Encode encodes a non-empty mono PCM16 clip at rate Hz.
func Encode(pcm []int16, rate int) ([]byte, error) {
	n := len(pcm)
	if !inRange(rate, 1, maxRate) || !inRange(n, 1, maxSamples) {
		return nil, errInvalid
	}
	m := fit(trainingPCM(pcm, 1), rate)
	data := m.header(n)
	units := budget(n, 1)
	var shapes []shaping
	if rate == 44100 || rate == 48000 {
		shapes = monoShaping(pcm, rate)
		m.hasBright = slices.Contains(shapes, protectLow)
	}
	// Hold one pool until its successor has had a chance to return upgrades.
	var pending curve
	var held int
	for start := 0; start < n; start += pool {
		next := m.plan(pcm[start:min(start+pool, n)], true)
		share := poolShare(units, n, start)
		if next.costs[0] == 0 {
			share = 0 // Wider codes would add noise to a perfectly predicted pool.
		}
		if start > 0 {
			d := returnUpgrades(pending.costs, next.costs, held, share)
			data = m.pack(data, &pending, held+d, shapes)
			if shapes != nil {
				shapes = shapes[pool/group:]
			}
			share -= d
		}
		pending, held = next, share
	}
	return m.pack(data, &pending, held, shapes), nil
}

// EncodeStereo encodes interleaved left/right PCM16 at rate Hz.
// The encoder chooses left/right or mid/side for the entire clip.
func EncodeStereo(pcm []int16, rate int) ([]byte, error) {
	n := len(pcm) / 2
	if !inRange(rate, 1, maxRate) || !inRange(n, 1, maxSamples) || len(pcm)%2 != 0 {
		return nil, errInvalid
	}
	// Independent quantization can introduce a stereo difference where
	// none existed. Check the whole input, since the training sample
	// alone can miss a passage with distinct channels.
	duplicate := true
	for i := 0; i < len(pcm); i += 2 {
		if pcm[i] != pcm[i+1] {
			duplicate = false
			break
		}
	}
	training := trainingPCM(pcm, 2)
	a := stereoChannels(training, true)
	models, cost := fitStereo(a, rate)
	useMS := true
	if !duplicate {
		lr := stereoChannels(training, false)
		direct, other := fitStereo(lr, rate)
		if other <= 2*cost {
			models, a, useMS = direct, lr, false
		}
	}

	data := [2][]byte{models[0].header(n), models[1].header(n)}
	units := budget(n, 2)
	for start := 0; start < n; start += pool {
		if n > pool {
			a = stereoChannels(pcm[2*start:2*min(start+pool, n)], useMS)
		}
		plans := [2]curve{models[0].plan(a[0], false), models[1].plan(a[1], false)}
		share := poolShare(units, n, start)
		if plans[0].costs[0]+plans[1].costs[0] == 0 {
			share = 0
		}
		var alloc [2]int
		if duplicate {
			// Only one-bit blocks can signal an exactly zero residual.
			alloc[0] = min(share, len(plans[0].costs)-1)
		} else {
			alloc, _ = split(&plans[0], &plans[1], share)
		}
		shapes := stereoShaping(a, rate)
		for j := range plans {
			if len(plans[j].samples) > group && alloc[j] > 0 {
				plans[j].solve(true)
			}
			data[j] = models[j].pack(data[j], &plans[j], alloc[j], shapes)
		}
	}
	prefix := uint32(len(data[0]))
	if useMS {
		prefix |= 1 << 31
	}
	out := make([]byte, 4, 4+len(data[0])+len(data[1]))
	le.PutUint32(out, prefix)
	out = append(out, data[0]...)
	return append(out, data[1]...), nil
}

func stereoChannels(pcm []int16, ms bool) [2][]int16 {
	n := len(pcm) / 2
	left, right := make([]int16, n), make([]int16, n)
	for i := range n {
		l, r := int(pcm[2*i]), int(pcm[2*i+1])
		if ms {
			l, r = (l+r)>>1, (l-r)>>1
		}
		left[i], right[i] = int16(l), int16(r)
	}
	return [2][]int16{left, right}
}
