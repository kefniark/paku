package suite

import (
	"strings"
	"testing"
)

func TestDistances(t *testing.T) {
	const result = `[{"Distance":0,"WorstDistance":0,"DistanceMS":0,"DistanceChannel":1,"GainDivisor":1},
		{"Distance":0.01,"WorstDistance":0.02,"DistanceMS":150,"DistanceChannel":2,"GainDivisor":1}]`
	db := 32.0
	rows := []Row{{Codec: PCM, Channels: 2, Rate: 48000, Frames: 24000},
		{Codec: Paku, Channels: 2, Rate: 48000, Frames: 24000, SNR: &db}}
	if err := applyDistances(rows, []byte(result)); err != nil {
		t.Fatal(err)
	}
	if *rows[0].Distance != 0 || *rows[1].WorstDistance != 0.02 || rows[1].DistanceChannel != 2 || rows[1].DistanceMS != 150 {
		t.Fatal(rows)
	}
	for _, bad := range []string{"[]", strings.Replace(result, "0.02", "null", 1),
		strings.Replace(result, `"Distance":0,`, `"Distance":0.1,`, 1),
		strings.Replace(result, "150", "501", 1), strings.Replace(result, "Channel\":2", "Channel\":3", 1),
		strings.Replace(result, "Divisor\":1", "Divisor\":2", 1)} {
		if err := applyDistances(rows, []byte(bad)); err == nil {
			t.Errorf("invalid model response accepted %s", bad)
		}
	}
}

func TestDistanceShortClip(t *testing.T) {
	rows := make([]Row, 1)
	if err := scoreSet("missing-interpreter", []packet{{info: Source{Rate: 48000, Frames: 4700}}}, rows); err != nil || rows[0].Distance != nil {
		t.Fatal("model must skip clips shorter than 100 ms", err)
	}
}

func TestDistanceGainChange(t *testing.T) {
	d := 0.01
	makeRun := func(gain float64) Results {
		return Results{Sources: []Source{{Sample: "x"}}, Rows: []Row{{Sample: "x", Codec: Paku, Distance: &d, WorstDistance: &d, GainDivisor: gain}}, Complexity: []Complexity{{Codec: Paku}}}
	}
	r := makeRun(1)
	if err := r.AddPrevious(makeRun(1.1)); err != nil || r.Rows[1].Distance != nil || r.Rows[1].WorstDistance != nil || r.Rows[0].Distance == nil {
		t.Fatalf("incomparable distances: %v, %v", r, err)
	}
}
