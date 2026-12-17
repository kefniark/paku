package main

import (
	"encoding/csv"
	"strings"
	"testing"

	"github.com/kefniark/paku/bench/internal/suite"
)

func TestQualityCSV(t *testing.T) {
	var buf strings.Builder
	zero := 0.0
	err := rows(&buf, suite.Results{Rows: []suite.Row{
		{Codec: "previous"},
		{Codec: "measured", Distance: &zero, WorstDistance: &zero, DistanceChannel: 1, GainDivisor: 1, WorstSNR: &zero, SNRChannel: 2, StereoDelta: &zero},
	}})
	if err != nil {
		t.Fatal(err)
	}
	table, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	if err != nil || len(table) != 3 || strings.Join(table[1][14:], ",") != ",,,,,,,," || strings.Join(table[2][14:], ",") != "0,0,0,1,1,0,0,2,0" {
		t.Fatalf("missing and zero scores must be distinct: %v, %v", table, err)
	}
}

func TestComplexityCSV(t *testing.T) {
	var csv strings.Builder
	r := suite.Results{Complexity: []suite.Complexity{
		{Codec: "PCM16", ByStage: map[string]int{"Core": 1, "Format": 0, "Playback": 2}, Decisions: 3, Functions: 2},
		{Codec: "Paku previous", ByStage: map[string]int{"Seeking": 4}, Decisions: 60, Functions: 24},
	}}
	if err := complexityRows(&csv, r); err != nil {
		t.Fatal(err)
	}
	const want = "codec,core,format,playback,decisions,functions\nPCM16,1,0,2,3,2\nPaku previous,,,,60,24\n"
	if csv.String() != want {
		t.Fatalf("unexpected complexity CSV %q", csv.String())
	}
}
