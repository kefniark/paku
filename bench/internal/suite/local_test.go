package suite

import (
	"math"
	"slices"
	"testing"
)

func TestLocalMetricsTail(t *testing.T) {
	// At 44.1 kHz, a 35 ms clip has a final 20 ms window off the hop grid.
	r := Row{Rate: 44100, Frames: 1544, Channels: 2}
	ref := make([]int16, 2*r.Frames)
	for i := range ref {
		ref[i] = -1000
	}
	out := slices.Clone(ref)
	out[len(out)-1] = 0
	r.localMetrics(pcmBytes(ref), out)
	if r.WorstSNR == nil || math.Abs(*r.WorstSNR-10*math.Log10(882)) > 1e-9 {
		t.Fatalf("missed error in final frame: %+v", r)
	}
	if r.SNRChannel != 2 || math.Abs(r.SNRMS-1000.0*662/44100) > 1e-9 {
		t.Fatalf("wrong location: %+v", r)
	}
}

func TestLocalMetricsOverlap(t *testing.T) {
	r := Row{Rate: 48000, Frames: 1920, Channels: 1}
	ref := make([]int16, r.Frames)
	for i := range ref {
		ref[i] = 4000
	}
	out := slices.Clone(ref)
	clear(out[480:1440])
	r.localMetrics(pcmBytes(ref), out)
	if r.WorstSNR == nil || *r.WorstSNR != 0 || r.SNRMS != 10 || r.SNRChannel != 1 || r.StereoDelta != nil {
		t.Fatalf("expected 0 dB in middle window: %+v", r)
	}
}

func TestLocalMetricsShort(t *testing.T) {
	for _, tc := range []struct {
		src, dst int16
		active   bool
	}{
		{32, 1000, false}, // Just below −60 dBFS.
		{33, 0, true},
		{1000, 1000, false}, // No finite SNR for a perfect match.
	} {
		r := Row{Rate: 32000, Frames: 1, Channels: 1}
		r.localMetrics(pcmBytes([]int16{tc.src}), []int16{tc.dst})
		if (r.WorstSNR != nil) != tc.active || (r.SNRChannel == 1) != tc.active || r.SNRMS != 0 {
			t.Errorf("source %d, decoded %d: %+v", tc.src, tc.dst, r)
		}
	}
}

func TestStereoDelta(t *testing.T) {
	for _, tc := range []struct {
		src, dst []int16
		want     float64
	}{
		{[]int16{3000, 1000}, []int16{2000, 0}, 10 * math.Log10(4)},
		{[]int16{2000, 0}, []int16{3000, 1000}, -10 * math.Log10(4)},
		{[]int16{32767, 32767}, []int16{32767, 32766}, 0},
		{[]int16{-32768, -32768}, []int16{-32768, 0}, 40},
		{[]int16{1000, -1000}, []int16{1000, 0}, -40},
	} {
		r := Row{Rate: 48000, Frames: 1, Channels: 2}
		r.localMetrics(pcmBytes(tc.src), tc.dst)
		if r.StereoDelta == nil {
			t.Fatalf("missing ratio for %v to %v", tc.src, tc.dst)
		}
		if math.IsNaN(*r.StereoDelta) || math.Abs(*r.StereoDelta-tc.want) > 1e-9 {
			t.Errorf("%v to %v: expected %.4f dB, got %.4f", tc.src, tc.dst, tc.want, *r.StereoDelta)
		}
	}
	r := Row{Rate: 48000, Frames: 1, Channels: 2}
	r.localMetrics(pcmBytes([]int16{1000, 0}), []int16{0, 0})
	if r.StereoDelta != nil {
		t.Fatal("undefined stereo ratio for silent output")
	}
}
