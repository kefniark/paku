package suite

import (
	"maps"
	"testing"
)

func TestComplexityStages(t *testing.T) {
	t.Chdir("../..")
	items, err := complexities()
	if err != nil {
		t.Fatal(err)
	}
	byCodec := map[string]map[string]int{}
	for _, item := range items {
		total := 0
		for _, k := range []string{"Core", "Format", "Playback"} {
			n, ok := item.ByStage[k]
			if !ok || n < 0 {
				t.Fatalf("%s missing %s", item.Codec, k)
			}
			total += n
		}
		if len(item.ByStage) != 3 || total != item.Decisions || total == 0 {
			t.Fatal(item)
		}
		byCodec[item.Codec] = item.ByStage
	}
	if len(byCodec) != len(Codecs) || byCodec[Paku] == nil || !maps.Equal(byCodec[QOA], byCodec[Search]) {
		t.Fatalf("inconsistent decoder scopes: %v", byCodec)
	}
}
