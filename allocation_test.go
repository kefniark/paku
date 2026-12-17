package paku

import (
	"math"
	"slices"
	"testing"
)

func TestPooledAttack(t *testing.T) {
	pcm := append(make([]int16, group), signal(group)...)
	b, e := Encode(pcm, 48000)
	if e != nil {
		t.Fatal(e)
	}
	var widths [2]int
	off := headerSize
	for g := range widths {
		off += 4
		for range group / block {
			w := widthFor(b[off])
			widths[g] += w
			off += 1 + w*unitBytes
		}
	}
	checkSize(t, len(b), len(pcm), 1)
	if off != len(b) || widths[0] >= widths[1] {
		t.Fatalf("wrong allocation %v", widths)
	}
	c, e := Open(b)
	if e != nil {
		t.Fatal(e)
	}
	v, _ := c.At(0)
	var silent [group]int16
	if v.Read(silent[:]) != group || silent != [group]int16{} {
		t.Fatal("silence")
	}
}

func TestWeightedAllocation(t *testing.T) {
	// With one upgrade left the loud attack can remove more total error,
	// while the smoother decay has much less high-frequency content.
	pcm := make([]int16, group+17)
	for i := range group {
		pcm[i] = int16(12000 - 24000*(i%2))
	}
	for i := group; i < len(pcm); i++ {
		pcm[i] = int16(500 - 8*(i-group))
	}
	c := curve{rank: make([]upgrade, 4), costs: make([]float64, 5), prices: []blockCosts{
		{cost: [3]int64{500, 100, 100}, scale: groupScale(pcm[:group])},
		{cost: [3]int64{80, 20, 20}, scale: groupScale(pcm[group:])},
	}}
	c.solve(false)
	if c.rank[0].index != 0 || c.costs[1] != 180 {
		t.Fatal("expected the unweighted pass to favor the attack")
	}
	c.solve(true)
	if c.rank[0].index != 1 {
		t.Fatal("expected the weighted pass to favor the decay")
	}
	c.solve(false)
	if c.rank[0].index != 0 || c.costs[1] != 180 {
		t.Fatal("weighting changed the retained costs")
	}
}

func TestMultiplePools(t *testing.T) {
	pcm := signal(pool + 37)
	data, e := Encode(pcm, 44100)
	if e != nil {
		t.Fatal(e)
	}
	checkSize(t, len(data), len(pcm), 1)
	c, e := Open(data)
	if e != nil {
		t.Fatal(e)
	}
	raw := make([]int16, len(pcm))
	v, _ := c.At(0)
	if v.Read(raw) != len(raw) {
		t.Fatal("length")
	}
	v, e = c.At(pool - 17)
	if e != nil {
		t.Fatal(e)
	}
	var tail [54]int16
	if v.Read(tail[:]) != 54 || !slices.Equal(tail[:], raw[pool-17:]) {
		t.Fatal("pool transition")
	}
}

// Check the complete packet against QOA independently of the allocator.
// The active signals here should spend all available six-byte upgrades.
func checkSize(t *testing.T, got, frames, channels int) {
	t.Helper()
	qoa := 8 + (8+16*channels)*((frames+5119)/5120) + 8*channels*((frames+19)/20)
	limit := int(7 * int64(qoa) / 10)
	minimum := (110+4*((frames+959)/960)+7*((frames+47)/48))*channels + 4*(channels-1)
	want := minimum + 6*(max(0, limit-minimum)/6)
	if got != want {
		t.Fatalf("%d frames, %d channels: got %d bytes, want %d (limit %d, minimum %d)", frames, channels, got, want, limit, minimum)
	}
}

func TestPacketBudget(t *testing.T) {
	for _, n := range []int{1, 48, 49, 480, 959, 960, 961, 5121} {
		for i, encode := range []func([]int16, int) ([]byte, error){Encode, EncodeStereo} {
			data, err := encode(signal(n*(i+1)), 48000)
			if err != nil {
				t.Fatal(err)
			}
			checkSize(t, len(data), n, i+1)
		}
	}
}

func TestSustainedBudget(t *testing.T) {
	// This six-harmonic tone triggered the old extra spending rule.
	pcm := make([]int16, 10*group)
	for i := range pcm {
		for h := 1; h <= 6; h++ {
			pcm[i] += int16(2400 * math.Sin(float64(i*h)*2*math.Pi/128))
		}
	}
	packet, err := Encode(pcm, 44100)
	if err != nil {
		t.Fatal(err)
	}
	checkSize(t, len(packet), len(pcm), 1)
}

func TestSilentPool(t *testing.T) {
	const n = 2 * group
	packet, err := EncodeStereo(make([]int16, 2*n), 48000)
	if err != nil {
		t.Fatal(err)
	}
	if len(packet) != 4+2*(110+2*4+40*7) {
		t.Fatalf("silence used %d bytes", len(packet))
	}
	clip, err := OpenStereo(packet)
	if err != nil {
		t.Fatal(err)
	}
	v, err := clip.At(0)
	if err != nil {
		t.Fatal(err)
	}
	var out [2 * n]int16
	if v.Read(out[:]) != len(out) || out != [2 * n]int16{} {
		t.Fatal("budget added noise to silence")
	}
}

func TestReturnUpgrades(t *testing.T) {
	// Budget indices increase from left to right. The previous pool
	// starts at index 1 and the following pool at index 2.
	for _, tt := range []struct {
		name       string
		prev, next []float64
		want       int
	}{
		{"joint minimum", []float64{12, 9, 6, 4}, []float64{5, 1, 6}, 1},
		{"full transfer", []float64{12, 9, 6, 4}, []float64{3, 4, 6}, 2},
		{"equal total", []float64{12, 9, 6, 4}, []float64{4, 2, 6}, 1},
		{"donor must improve", []float64{12, 9, 6, 4}, []float64{7, 6, 6}, 0},
		{"recipient protected", []float64{12, 9, 10, 11}, []float64{1, 2, 6}, 0},
		{"recipient full", []float64{12, 9}, []float64{1, 2, 6}, 0},
	} {
		if got := returnUpgrades(tt.prev, tt.next, 1, 2); got != tt.want {
			t.Errorf("%s: moved %d, want %d", tt.name, got, tt.want)
		}
	}
	if returnUpgrades([]float64{0, 0}, []float64{0, 1}, 0, 1) != 0 ||
		returnUpgrades([]float64{2, 1, 0}, []float64{0}, 1, 0) != 0 {
		t.Fatal("moved upgrades into or out of a silent pool")
	}
}

func TestMonoPoolTransfer(t *testing.T) {
	// The quiet tail still benefits from the last upgrade. At the
	// quantizer floor, extra bits introduce error and should go back.
	for _, tc := range []struct {
		divisor  int16
		transfer bool
	}{{100, false}, {16000, true}} {
		pcm := signal(pool + pool/2)
		for i := pool; i < len(pcm); i++ {
			pcm[i] /= tc.divisor
		}
		data, err := Encode(pcm, 48000)
		if err != nil {
			t.Fatal(err)
		}
		checkSize(t, len(data), len(pcm), 1)
		c, err := Open(data)
		if err != nil {
			t.Fatal(err)
		}
		// The first pool contains exactly two thirds of the blocks.
		off, used := headerSize, 0
		for i := 0; i < pool; i += block {
			if i%group == 0 {
				off += 4
			}
			w := widthFor(data[off])
			used += w - 1
			off += 1 + unitBytes*w
		}
		initial := poolShare(budget(len(pcm), 1), len(pcm), 0)
		if used < initial || (used > initial) != tc.transfer {
			t.Fatalf("tail divisor %d: first pool used %d upgrades from initial share %d", tc.divisor, used, initial)
		}
		v, err := c.At(pool - 1)
		if err != nil {
			t.Fatal(err)
		}
		if v.Read(make([]int16, pool/2+2)) != pool/2+1 {
			t.Fatal("incomplete tail")
		}
	}
}

func TestUpgradeOrder(t *testing.T) {
	// Block zero's second bit saves more than its first. Keep them
	// together, and resolve ties with the next block in source order.
	c := curve{rank: make([]upgrade, 4), costs: make([]float64, 5), prices: []blockCosts{
		{cost: [3]int64{12, 11, 2}, scale: 2},
		{cost: [3]int64{9, 4, 1}, scale: 1},
	}}
	for _, weighted := range []bool{false, true} {
		c.solve(weighted)
		for k := 0; k <= 4; k++ {
			s := c.widths(k)
			first := min(2, k)
			if weighted {
				first = max(0, k-2)
			}
			if int(s[0]) != 1+first || int(s[1]) != 1+k-first {
				t.Fatalf("weighted %v, budget %d: wrong widths", weighted, k)
			}
		}
	}
}
