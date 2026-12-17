package paku

import (
	"cmp"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

// Reserve extra workers only when there is spare capacity. A caller
// always participates and never waits for a reservation.
var searchWorkers atomic.Int32

func parallelSearch(n int, search func(int)) {
	if n == 0 {
		return
	}
	active := searchWorkers.Add(1)
	defer searchWorkers.Add(-1)
	extra := min(int32(n-1), int32(runtime.GOMAXPROCS(0))-active)
	if extra <= 0 || !searchWorkers.CompareAndSwap(active, active+extra) {
		for i := range n {
			search(i)
		}
		return
	}
	defer searchWorkers.Add(-extra)
	var next atomic.Int32
	work := func() {
		for {
			i := int(next.Add(1) - 1)
			if i >= n {
				return
			}
			search(i)
		}
	}
	var wg sync.WaitGroup
	for range extra {
		wg.Go(work)
	}
	work()
	wg.Wait()
}

// Each block offers two six-byte upgrades. Each one trades
// the same number of bytes for an estimated reduction in error.
type upgrade struct {
	saving float64
	index  int
}
type blockCosts struct {
	cost  [3]int64
	scale float64
}

type curve struct {
	prices  []blockCosts
	rank    []upgrade
	samples []int16
	costs   []float64
}

// Estimate the three candidate widths for each block in this pool.
func (m *model) plan(a []int16, weighted bool) curve {
	n := (len(a) + block - 1) / block
	c := curve{samples: a, prices: make([]blockCosts, n), rank: make([]upgrade, 2*n), costs: make([]float64, 2*n+1)}
	m.estimate(a, c.prices)
	c.solve(weighted)
	return c
}

// Estimate masking with the RMS of successive sample differences.
// The floor limits the weight of near-silence.
func groupScale(pcm []int16) float64 {
	var energy float64
	for j := 1; j < len(pcm); j++ {
		d := float64(pcm[j]) - float64(pcm[j-1])
		energy += d * d
	}
	return 64 + math.Sqrt(energy/float64(len(pcm)))
}

// Rank the individual upgrades once for all budgets. When reaching
// three bits helps more than reaching two, average the two savings
// so both upgrades stay together. A budget can split the last pair.
func (c *curve) solve(weighted bool) {
	var cost float64
	for i, p := range c.prices {
		scale := 1.0
		if weighted {
			scale = p.scale
		}
		cost += float64(p.cost[0]) / scale
		a, b := float64(p.cost[0]-p.cost[1])/scale, float64(p.cost[1]-p.cost[2])/scale
		if b > a {
			a = (a + b) * .5
			b = a
		}
		c.rank[2*i], c.rank[2*i+1] = upgrade{a, i}, upgrade{b, i}
	}
	slices.SortFunc(c.rank, func(x, y upgrade) int {
		if x.saving == y.saving {
			return x.index - y.index
		}
		return cmp.Compare(y.saving, x.saving)
	})
	c.costs[0] = cost
	for i, v := range c.rank {
		cost -= v.saving
		c.costs[i+1] = cost
	}
}

func (c *curve) widths(k int) []uint8 {
	widths := make([]uint8, len(c.prices))
	for i := range widths {
		widths[i] = 1
	}
	for _, u := range c.rank[:k] {
		widths[u.index]++
	}
	return widths
}

func (m *model) pack(data []byte, c *curve, k int, shapes []shaping) []byte {
	widths := c.widths(k)
	steps := m.finish(c.samples, widths, shapes)
	for j, s := range steps {
		if i := j * block; i%group == 0 {
			f := history(c.samples, i)
			data = le.AppendUint16(data, uint16(f.older))
			data = le.AppendUint16(data, uint16(f.newer))
		}
		data = append(data, s.tag)
		data = append(data, s.bits[:int(widths[j])*unitBytes]...)
	}
	return data
}

func split(l, r *curve, budget int) ([2]int, float64) {
	best, k := math.Inf(1), 0
	for i := max(0, budget-len(r.costs)+1); i <= min(budget, len(l.costs)-1); i++ {
		if x := l.costs[i] + r.costs[budget-i]; x < best {
			best, k = x, i
		}
	}
	return [2]int{k, budget - k}, best
}

// returnUpgrades moves six-byte upgrades back one mono pool. A wider
// route can cost more error in a quiet tail. Only move bytes when the
// tail improves and the preceding pool is at least as good. Keep the
// smallest transfer on ties and leave perfectly predicted pools alone.
func returnUpgrades(prev, next []float64, held, share int) int {
	if held == 0 || share == 0 {
		return 0
	}
	best, move := prev[held]+next[share], 0
	for d := 1; d <= min(len(prev)-1-held, share); d++ {
		a, b := prev[held+d], next[share-d]
		if a <= prev[held] && b < next[share] && a+b < best {
			best, move = a+b, d
		}
	}
	return move
}
