package paku

import (
	"math"
	"slices"
	"testing"
)

func TestShortlistTies(t *testing.T) {
	var m model
	for i := range m.bank {
		m.bank[i] = [2]int32{8192, 0}
	}
	raw := []int16{3}
	state := searchState{f: seed(3, 3)}
	order := m.order(raw, state.f)
	var picks [2]candidate
	m.shortlist(raw, state, order[:4], 0, 1, 0, picks[:])
	// Zero-valued gains tie. Preserve the first two in scan order.
	if picks != [2]candidate{{tag: 0}, {tag: 1}} {
		t.Fatal(picks)
	}
}

// A completed search must return the same path at every looser limit.
func TestSearchBlockCutoff(t *testing.T) {
	pcm := signal(block)
	start := searchState{f: history(pcm, 0), last: -200}
	values := levels(1400)
	for width := 1; width <= 3; width++ {
		search := func(limit int64) path {
			return searchBlock(pairs[3], pcm, start, &values, width, limit, 4, 0)
		}
		best := search(math.MaxInt64)
		if best.cost <= 0 || best.cost == math.MaxInt64 {
			t.Fatal("expected a finite, positive cost")
		}
		for _, limit := range []int64{best.cost / 2, best.cost} {
			if got := search(limit); got.cost != limit {
				t.Fatalf("width %d returned cost %d at cutoff %d", width, got.cost, limit)
			}
		}
		if search(best.cost+1) != best {
			t.Fatalf("width %d changed the winning path with a looser cutoff", width)
		}
	}
}

// Reference form of the two-sample penalty before factoring out
// the terms common to all codes for one parent.
func referenceDistortion(d, previous, weight int64) int64 {
	if weight == 0 {
		return 16 * d * d
	}
	if weight < 0 {
		weight, previous = -weight, -previous
	}
	return (16-2*weight)*d*d + weight*(d+previous)*(d+previous)
}

func TestNoiseShaping(t *testing.T) {
	// A zero predictor with a single zero residual leaves the source
	// sample as the entire error, so this exercises the actual search.
	score := func(sample int16, previous int32, weight int64) int64 {
		return searchBlock([2]int32{}, []int16{sample}, searchState{last: previous},
			&[8]int32{}, 1, math.MaxInt64, weight, 0).cost
	}
	if score(1, -1, 5) == 0 {
		t.Fatal("lost a one-unit error")
	}
	smooth := tilt([]int16{1000, 1001, 1002, 1003}, 48000)
	alternating := tilt([]int16{1000, -1000, 1000, -1000}, 48000)
	if smooth <= 0 || alternating >= 0 || tilt([]int16{0, 0}, 48000) != 0 {
		t.Fatal("incorrect lag-one tilt")
	}
	if score(100, -100, smooth) >= score(100, 100, smooth) ||
		score(100, 100, alternating) >= score(100, -100, alternating) {
		t.Fatal("incorrect noise shaping direction")
	}
}

// Replay each selected tag from decoded history, including a partial
// final block. Allocation costs are estimates, so check the actual codes.
func TestRouteErrorHistory(t *testing.T) {
	pcm := signal(group + block + 1)
	m := model{rate: 48000, bank: pairs}
	m.setGains(m.fitGains(pcm))
	plan := m.plan(pcm, false)
	k := budget(len(pcm), 1)
	c, err := Open(m.pack(m.header(len(pcm)), &plan, k, nil))
	if err != nil {
		t.Fatal(err)
	}
	v, err := c.At(0)
	if err != nil {
		t.Fatal(err)
	}
	y := make([]int16, len(pcm))
	if v.Read(y) != len(y) {
		t.Fatal("short decode")
	}
	widths := plan.widths(k)
	steps := m.finish(pcm, widths, nil)
	var prev int64
	for i := 0; i < len(pcm); i += block {
		f := history(y, i)
		if i%group == 0 {
			f = history(pcm, i)
			prev = 0
		}
		raw := pcm[i:min(i+block, len(pcm))]
		weight := tilt(raw, m.rate)
		s := steps[i/block]
		start := searchState{f: f, last: int32(prev)}
		p := searchBlock(m.bank[s.tag>>5], raw, start, &m.values[s.tag&31], widthFor(s.tag), math.MaxInt64, weight, 0)
		var cost int64
		for j, x := range raw {
			diff := int64(x) - int64(y[i+j])
			cost += referenceDistortion(diff, prev, weight)
			prev = diff
		}
		if p.data != s.bits || p.cost != cost {
			t.Fatalf("wrong reconstruction history at sample %d", i)
		}
	}
}

func TestBrightGroups(t *testing.T) {
	// Bin 168 falls below 8 kHz at 44.1 kHz and above it at 48 kHz.
	var tone [group]int16
	for i := range tone {
		tone[i] = int16(10000 * math.Sin(2*math.Pi*168*float64(i)/group))
	}
	if monoShaping(tone[:], 44100)[0] != 0 || monoShaping(tone[:], 48000)[0] != protectLow {
		t.Fatal("expected the cutoff to follow the sample rate")
	}
	for _, rate := range []int{44100, 48000} {
		// Both tones occupy exact bins at both rates. A partial final
		// group of silence must contribute no energy.
		pcm := make([]int16, 2*group+17)
		for i := range group {
			pcm[i] = int16(12000 * math.Sin(2*math.Pi*float64(i)/48))
			pcm[group+i] = int16(4000 * math.Sin(2*math.Pi*float64(i)/4))
		}
		if got := monoShaping(pcm, rate); !slices.Equal(got, []shaping{0, protectLow, 0}) {
			t.Fatalf("%d Hz local trigger %v", rate, got)
		}
		for i := range group {
			pcm[i] /= 8
		}
		if got := monoShaping(pcm, rate); !slices.Equal(got, []shaping{protectLow, protectLow, protectLow}) {
			t.Fatalf("%d Hz whole clip trigger %v", rate, got)
		}
	}
}

func TestBrightGroupsWithLittleLowFrequencyEnergy(t *testing.T) {
	// A 4 kHz region dominates each group. Vary the energy in the
	// bands below 2 kHz and above 8 kHz independently.
	for _, rate := range []int{44100, 48000} {
		for _, tc := range []struct {
			low, high float64
			want      bool
		}{
			{200, 4000, true},  // 0.03% low, 14% high
			{500, 4000, false}, // 0.22% low
			{200, 3000, false}, // 8% high
			{0, 0, false},      // isolated midrange tone
		} {
			pcm := make([]int16, group+17)
			for i := range group {
				phase := 2 * math.Pi * float64(i)
				pcm[i] = int16(tc.low*math.Sin(phase/48) + 10000*math.Sin(phase/12) + tc.high*math.Sin(phase/4))
			}
			if got := monoShaping(pcm, rate); (got[0] == protectLow) != tc.want || got[0] != got[1] {
				t.Fatalf("%d Hz, amplitudes %g/%g: got %v", rate, tc.low, tc.high, got)
			}
		}
	}
}

// Check the accumulated penalty independently on a path with one code.
// Carry both error terms across a block boundary, including negative
// values where signed division must round toward zero.
func TestLowFrequencyCost(t *testing.T) {
	pcm := []int16{32767, -32768, -30000, -303, 7, 34, 105}
	var prev, low, cost int64
	for _, x := range pcm {
		d := int64(x)
		low = d + 7*low/8
		cost += referenceDistortion(d, prev, 3) + 4*low*low
		prev = d
	}
	var values [8]int32
	p := searchBlock([2]int32{}, pcm[:3], searchState{}, &values, 1, math.MaxInt64, 3, protectLow)
	q := searchBlock([2]int32{}, pcm[3:], p.searchState, &values, 1, math.MaxInt64, 3, protectLow)
	if p.cost+q.cost != cost || int64(q.filtered) != low {
		t.Fatalf("got cost %d and state %d, want %d and %d", p.cost+q.cost, q.filtered, cost, low)
	}
}

func TestMonoShaping(t *testing.T) {
	// The first and last groups should keep their allocation and codes.
	// Only the middle group may choose a different tag or residuals.
	pcm := make([]int16, 2*group+block+13)
	for i := range pcm {
		pcm[i] = int16(22000 * math.Sin(2*math.Pi*float64(i)/48))
		if i >= group && i < 2*group {
			pcm[i] = int16(6000*math.Sin(2*math.Pi*float64(i)/4) + float64(i*179%2311-1155))
		}
	}
	for _, rate := range []int{32000, 44100, 48000} {
		m := fit(pcm, rate)
		m.hasBright = rate != 32000
		c := m.plan(pcm, true)
		base := m.pack(m.header(len(pcm)), &c, budget(len(pcm), 1), nil)
		got, err := Encode(pcm, rate)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(base) || !slices.Equal(got[:headerSize], base[:headerSize]) {
			t.Fatal("changed size or header")
		}
		off := headerSize
		var changed bool
		for i := 0; i < len(pcm); i += block {
			if i%group == 0 {
				if !slices.Equal(got[off:off+4], base[off:off+4]) {
					t.Fatal("changed seed")
				}
				off += 4
			}
			if widthFor(got[off]) != widthFor(base[off]) {
				t.Fatal("changed width")
			}
			next := off + 1 + widthFor(got[off])*unitBytes
			if !slices.Equal(got[off:next], base[off:next]) {
				if i/group != 1 {
					t.Fatalf("unexpected change at %d", i)
				}
				changed = true
			}
			off = next
		}
		if changed != (rate != 32000) {
			t.Fatalf("unexpected shaping at %d Hz", rate)
		}
	}
}

// Compare the midpoint shortcut with an exhaustive nearest-level scan.
// Score with tilted error only after choosing each level.
func TestGreedyCost(t *testing.T) {
	pcm := signal(block)
	start := searchState{f: seed(-32768, 32767), last: -713}
	for _, gain := range []int32{0, 1, 184, 16384} {
		row := levels(gain)
		for w := range 3 {
			for _, weight := range []int64{-5, 0, 4} {
				f, last := start.f, int64(start.last)
				var want int64
				for _, x := range pcm {
					pred := f.predict(pairs[2])
					r := row[0]
					for _, q := range row[1 : 2<<w] {
						if math.Abs(float64(int32(x)-pred-q)) < math.Abs(float64(int32(x)-pred-r)) {
							r = q
						}
					}
					y := clip16(pred + r)
					diff := int64(x) - int64(y)
					want += 16*diff*diff + 2*weight*last*diff + max(weight, -weight)*(last*last-diff*diff)
					f, last = f.next(y), diff
				}
				for _, limit := range []int64{math.MaxInt64, want / 2} {
					got := greedyCost(pcm, start, pairs[2], &row, w, weight, limit)
					if got != min(want, limit) {
						t.Fatalf("gain %d, width %d, tilt %d: got %d, want %d", gain, w+1, weight, got, min(want, limit))
					}
				}
			}
		}
	}
}

// The second pool must use its own brightness flags even though the
// first pool is held until their budgets have been compared.
func TestMonoBrightTail(t *testing.T) {
	const rate = 48000
	a := make([]int16, pool+group)
	for i := range a {
		a[i] = int16(15000 * math.Sin(float64(i)*.08))
		if i >= pool {
			a[i] = int16(6000*math.Sin(float64(i)*math.Pi/2) + float64(i*179%2311-1155))
		}
	}
	flags := monoShaping(a, rate)
	if flags[0] != 0 || flags[len(flags)-1] != protectLow {
		t.Fatal("expected a bright tail only")
	}
	packet, err := Encode(a, rate)
	if err != nil {
		t.Fatal(err)
	}
	m := fit(trainingPCM(a, 1), rate)
	m.hasBright = true
	first, last := m.plan(a[:pool], true), m.plan(a[pool:], true)
	units := budget(len(a), 1)
	k := poolShare(units, len(a), pool)
	k -= returnUpgrades(first.costs, last.costs, units-k, k)
	want := m.pack(nil, &last, k, []shaping{protectLow})
	if slices.Equal(want, m.pack(nil, &last, k, nil)) {
		t.Fatal("fixture does not exercise shaping")
	}
	if !slices.Equal(packet[len(packet)-len(want):], want) {
		t.Fatal("wrong shaping in final pool")
	}
}
