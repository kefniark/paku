package paku

import "math"

type choice struct {
	tag  byte
	bits [3 * unitBytes]byte
}

// Filtered errors travel with the reconstructed predictor history.
// The largest possible magnitude is 8 * 65535 for low-band protection.
type searchState struct {
	f                        filter
	last, filtered, previous int32
}

type candidate struct {
	tag  byte
	cost int64
}

type estimate struct {
	energy, peak float64
	index        int
}

func (m *model) order(raw []int16, start filter) (order [8]estimate) {
	for idx, p := range m.bank {
		en, peak := openLoop(raw, start, p)
		j := idx
		for j > 0 && order[j-1].energy > en {
			order[j] = order[j-1]
			j--
		}
		order[j] = estimate{en, peak, idx}
	}
	return
}

func seed(a, b int16) filter          { return filter{int32(a), int32(b)} }
func history(a []int16, i int) filter { return seed(a[max(0, i-2)], a[max(0, i-1)]) }

// Follow a single path to score a predictor and gain. Compare the
// doubled absolute residual to quantizer midpoints before clipping.
// Use the same tilted error as the full search to rank the result.
func greedyCost(raw []int16, from searchState, pair [2]int32, levels *[8]int32, w int, weight int64, limit int64) int64 {
	mag := max(weight, -weight)
	stretch := 16 - mag
	a := levels[0] + levels[2]
	b := levels[2] + levels[4]
	c := levels[4] + levels[6]
	f, last := from.f, from.last
	var cost int64
	for _, x := range raw {
		pred := f.predict(pair)
		target := int32(x) - pred
		amp := 2 * max(target, -target)
		r := levels[0]
		if w >= 1 && amp > a {
			r = levels[2]
		}
		if w == 2 && amp > b {
			r = levels[4]
		}
		if w == 2 && amp > c {
			r = levels[6]
		}
		if target < 0 {
			r = -r
		}
		value := clip16(pred + r)
		d, e := int64(x)-int64(value), int64(last)
		cost += stretch*d*d + 2*weight*d*e + mag*e*e
		if cost >= limit {
			return limit
		}
		f, last = f.next(value), int32(d)
	}
	return cost
}

// Keep the best nearby gains across predictors. Planning needs only
// one score, reconstruction runs the full search on the finalists.
func (m *model) shortlist(raw []int16, from searchState, order []estimate, w, radius int, weight int64, picks []candidate) {
	lo, hi := gainBands[w], gainBands[w+1]
	if w == 0 {
		lo = 0
	}
	for i := range picks {
		picks[i].cost = math.MaxInt64
	}
	for _, e := range order {
		target := gainTargets(e.energy, e.peak, len(raw))[w]
		k := lo
		for k+1 < hi && float64(m.gains[k]+m.gains[k+1]) < 2*target {
			k++
		}
		for g := max(lo, k-radius); g < min(hi, k+radius+1); g++ {
			i := len(picks) - 1
			cost := greedyCost(raw, from, m.bank[e.index], &m.values[g], w, weight, picks[i].cost)
			if cost >= picks[i].cost {
				continue
			}
			for i > 0 && cost < picks[i-1].cost {
				picks[i] = picks[i-1]
				i--
			}
			picks[i] = candidate{byte(e.index*32 + g), cost}
		}
	}
}

// Approximate each width from source history once, before allocation.
func (m *model) estimate(a []int16, prices []blockCosts) {
	parallelSearch((len(a)+group-1)/group, func(g int) {
		x := a[g*group : min(len(a), (g+1)*group)]
		// The single-path estimate underfunds some quiet decays.
		// Retain the original weighting for mono clips with bright
		// groups to avoid taking bits away from their attacks.
		scale := groupScale(x)
		if !m.hasBright {
			scale = math.Pow(scale, 1.75)
		}
		for i := g * group; i < min(len(a), (g+1)*group); i += block {
			raw := a[i:min(i+block, len(a))]
			f := history(a, i)
			order := m.order(raw, f)
			weight := tilt(raw, m.rate)
			p := &prices[i/block]
			p.scale = scale
			for w := range 3 {
				var best [1]candidate
				m.shortlist(raw, searchState{f: f}, order[:2], w, 1, weight, best[:])
				p.cost[w] = best[0].cost
			}
		}
	})
}

// Re-evaluate the selected width with actual reconstructed history.
// Each group starts at the decoder's restart seeds.
func (m *model) finish(a []int16, widths []uint8, shapes []shaping) []choice {
	steps := make([]choice, len(widths))
	const stride = group / block
	parallelSearch((len(a)+group-1)/group, func(g int) {
		state := searchState{f: history(a, g*group)}
		var shape shaping
		if shapes != nil {
			shape = shapes[g]
		}
		for j := g * stride; j < min(len(steps), (g+1)*stride); j++ {
			i := j * block
			raw := a[i:min(i+block, len(a))]
			order := m.order(raw, history(a, i))
			w := int(widths[j])
			weight := tilt(raw, m.rate)
			// Greedy ranking misses more good predictors and gains at
			// narrow widths. Three-bit blocks benefit little from extra paths.
			var candidates [6]candidate
			picks := candidates[:]
			if w == 3 {
				picks = candidates[:2]
			}
			m.shortlist(raw, state, order[:4], w-1, 2, weight, picks)
			best := path{cost: math.MaxInt64}
			for _, t := range picks {
				tag := t.tag
				p := searchBlock(m.bank[tag>>5], raw, state, &m.values[tag&31], w, best.cost, weight, shape)
				if p.cost < best.cost {
					best = p
					steps[j] = choice{tag, p.data}
				}
			}
			state = best.searchState
		}
	})
	return steps
}

// Tilt uses lag-one correlation. For smooth material prefer alternating
// errors, for negatively correlated material prefer like-signed errors.
// Reduce the strength at low rates where high frequencies remain audible.
func tilt(pcm []int16, rate int) int64 {
	var cross, energy int64
	for i := 1; i < len(pcm); i++ {
		a, b := int64(pcm[i-1]), int64(pcm[i])
		cross += 2 * a * b
		energy += a*a + b*b
	}
	if energy == 0 {
		return 0
	}
	return cross * 5 * int64(min(rate, 44100)) / (energy * 44100)
}

type path struct {
	cost int64
	searchState
	data [3 * unitBytes]byte
}

// Keep eight paths. Abandon a predictor and scale once the cost bound is unreachable.
func searchBlock(pair [2]int32, pcm []int16, start searchState, values *[8]int32, width int, limit, weight int64, shape shaping) path {
	const capacity = 8
	// Rank compact extensions first. Copy histories and pack codes
	// only for the survivors once all parents have been scored.
	type pick struct {
		cost         int64
		diff         int32
		parent, code uint8
	}
	var top [capacity]pick
	var a, b [capacity]path
	cur, next := &a, &b
	cur[0].searchState = start
	count := 1
	// Expand the two-sample penalty so each parent pays its fixed
	// cost once. With m = abs(weight), error d and previous error e,
	// the penalty is (16-m)*d*d + 2*weight*e*d + m*e*e.
	magnitude := max(weight, -weight)
	// The band penalty adds shape*(d+feedback)^2. Compute its
	// constant and linear terms just once per parent as well.
	stretch := 16 - magnitude + int64(shape)
	levels := 1 << width
	if values[0] == 0 {
		levels = 1
	}
	for i, sample := range pcm {
		n := 0
		cutoff := limit
		bit := uint(i * width)
		for j := 0; j < count; j++ {
			p := &cur[j]
			// Parents are sorted and adding an error cannot lower the cost.
			if p.cost >= cutoff {
				break
			}
			pred := p.f.predict(pair)
			last := int64(p.last)
			fixed := p.cost + magnitude*last*last
			linear := 2 * weight * last
			if shape != 0 {
				bias := int64(p.feedback(shape))
				fixed += int64(shape) * bias * bias
				linear += 2 * int64(shape) * bias
			}

			for code := 0; code < levels; code++ {
				r := values[code]
				x := clip16(pred + r)
				diff := int32(sample) - x
				d := int64(diff)
				cost := fixed + d*(stretch*d+linear)
				if cost >= cutoff {
					continue
				}
				k := min(n, capacity-1)
				for k > 0 && top[k-1].cost > cost {
					top[k] = top[k-1]
					k--
				}
				top[k] = pick{cost, diff, uint8(j), uint8(code)}
				n = min(n+1, capacity)
				if n == capacity {
					cutoff = top[capacity-1].cost
				}
			}
		}
		if n == 0 {
			return path{cost: limit}
		}
		for k := 0; k < n; k++ {
			win := top[k]
			p := &cur[win.parent]
			q := &next[k]
			q.cost = win.cost
			q.last = win.diff
			q.f = p.f.next(int32(sample) - win.diff)
			if shape != 0 {
				q.filtered = win.diff + p.feedback(shape)
				q.previous = p.filtered
			}
			q.data = p.data
			q.data[bit/8] |= win.code << (bit % 8)
			if bit%8+uint(width) > 8 {
				q.data[bit/8+1] = win.code >> (8 - bit%8)
			}
		}
		count = n
		cur, next = next, cur
	}
	return cur[0]
}
