package report

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/kefniark/paku/bench/internal/suite"
)

func embedded(t *testing.T, data any) []byte {
	t.Helper()
	var out strings.Builder
	if err := Write(&out, data); err != nil {
		t.Fatal(err)
	}
	_, tail, found := strings.Cut(out.String(), `<script type="application/json" id="results">`)
	body, _, closed := strings.Cut(tail, "</script>")
	if !found || !closed || strings.Contains(body, "<") {
		t.Fatal("unescaped or missing JSON element")
	}
	return []byte(body)
}

func TestEmbeddedMeasurements(t *testing.T) {
	const sample = "</script><script>alert(1)</script> & 🎵"
	body := embedded(t, map[string]string{"Sample": sample})
	var got map[string]string
	if err := json.Unmarshal(body, &got); err != nil || got["Sample"] != sample {
		t.Fatalf("failed to recover sample name: %v, %v", got, err)
	}
}

func TestMixedComplexity(t *testing.T) {
	// A measured zero must stay distinct from an unavailable historical stage.
	want := []suite.Complexity{
		{Codec: "PCM16", Decisions: 2, ByStage: map[string]int{"Core": 1, "Format": 0, "Playback": 1}},
		{Codec: "Paku", Limit: 50, Decisions: 49, ByStage: map[string]int{"Core": 2, "Format": 28, "Playback": 19}},
		{Codec: "Paku previous", Decisions: 45},
		{Codec: "QOA", Decisions: 29},
	}
	var got suite.Results
	if err := json.Unmarshal(embedded(t, suite.Results{Complexity: want}), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Complexity, want) {
		t.Fatalf("complexity data changed in the report: %+v", got.Complexity)
	}
}

func TestUnrepresentableNumber(t *testing.T) {
	var out strings.Builder
	if err := Write(&out, math.Inf(1)); err == nil || out.Len() != 0 {
		t.Fatal("expected an error before emitting a partial report")
	}
}
