package suite

import (
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMetrics(t *testing.T) {
	ref := pcmBytes([]int16{-20000, 20000})
	if v, err := snr(ref, []int16{-20000, 20000}); err != nil || v != nil {
		t.Fatal("exact reproduction", v, err)
	}
	if v, err := snr(ref, []int16{-10000, 10000}); err != nil || v == nil || math.Abs(*v-6.020599913) > 1e-8 {
		t.Fatal("half amplitude", v, err)
	}
	if _, err := snr(ref, []int16{1}); err == nil {
		t.Fatal("accepted truncated PCM")
	}
	if i := loudest([]int16{1, 0, 0, -32768, 10, 0, 0, 10}, 2, 2); i != 1 {
		t.Fatalf("stereo window starts at %d", i)
	}
	if i := loudest([]int16{1, -1, 1}, 2, 1); i != 0 {
		t.Fatal("window tie")
	}
	if v := percentile([]int64{1, 2, 3, 4, 5}, 99); v != 5 {
		t.Fatal(v)
	}
}

func TestMismatchedCodecOrder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte(`{"Codecs":["QOA","PCM16","QOA search","SEA","MP3","Paku"],"Entries":[{}]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadPackets(dir, Codecs); err == nil || !strings.Contains(err.Error(), "./cmd/prepare") {
		t.Fatalf("expected regeneration instructions for obsolete packets, got %v", err)
	}
}

func TestDecodeBoundaries(t *testing.T) {
	for _, codec := range Codecs {
		t.Run(codec, func(t *testing.T) {
			if codec == MP3 {
				if _, err := exec.LookPath("lame"); err != nil {
					t.Skip("LAME unavailable")
				}
			}
			for _, ch := range []int{1, 2} {
				s := sample{Source: Source{Channels: ch, Frames: 257, Rate: 48000}, pcm: make([]int16, ch*257)}
				for i := range s.pcm {
					s.pcm[i] = int16(i * 2713)
				}
				b, err := s.encode(codec)
				if err != nil {
					t.Fatal(err)
				}
				p := packet{info: s.Source, data: b, codec: codec}
				if codec == Paku {
					for _, field := range []string{"rate", "frames", "channels"} {
						wrong := p
						switch field {
						case "rate":
							wrong.info.Rate++
						case "frames":
							wrong.info.Frames++
						case "channels":
							wrong.info.Channels = 3 - ch
						}
						if err := wrong.admit(); err == nil {
							t.Fatalf("accepted wrong Paku %s for %d channels", field, ch)
						}
					}
				}
				if ch == 2 {
					if err := p.admit(); err != nil {
						t.Fatal(err)
					}
					v, err := p.voice()
					if err != nil {
						t.Fatal(err)
					}
					if n, err := v.Read(make([]int16, 3)); n != 0 || err != io.ErrShortBuffer {
						t.Fatalf("partial stereo frame accepted: %d %v", n, err)
					}
				}
				want := make([]int16, len(s.pcm))
				if err := p.decode(want, len(want), nil); err != nil {
					t.Fatal(err)
				}
				if codec == PCM && !slices.Equal(s.pcm, want) {
					t.Fatal("PCM mismatch")
				}
				for _, frames := range []int{1, 20, 128} {
					dst := make([]int16, len(want))
					var ticks []int64
					if err := p.decode(dst, frames*ch, &ticks); err != nil {
						t.Fatal(err)
					}
					if len(ticks) != s.Frames/frames || !slices.Equal(dst, want) {
						t.Fatalf("buffer %d channels %d", frames, ch)
					}
				}
			}
		})
	}
}

func TestPrevious(t *testing.T) {
	s := Source{Sample: "hit", Category: "UI", Channels: 1, Frames: 100, Rate: 48000, SHA256: "abc"}
	r := Results{Sources: []Source{s}, Rows: []Row{{Codec: Paku, Sample: s.Sample, Category: s.Category, Frames: s.Frames, Channels: s.Channels, Rate: s.Rate}}, Complexity: []Complexity{{Codec: Paku}}, Voices: []Voices{{Codec: Paku, Count: 128, Callbacks: 320}}}
	prior := r
	// Import only Paku from the comparison run.
	prior.Rows = append([]Row{{Codec: PCM}, {Codec: QOA}}, r.Rows...)
	if err := r.AddPrevious(prior); err != nil {
		t.Fatal(err)
	}
	if len(r.Rows) != 2 || r.Rows[1].Codec != "Paku previous" || len(r.Voices) != 2 || len(r.Complexity) != 2 {
		t.Fatal(r)
	}
	for _, edit := range []func(*Results){
		func(r *Results) { r.Sources = slices.Clone(r.Sources); r.Sources[0].SHA256 = "different" },
		func(r *Results) { r.Buffer++ },
		func(r *Results) { r.Voices = nil },
		func(r *Results) { r.Rows = nil },
	} {
		bad := prior
		edit(&bad)
		cur := prior
		if err := cur.AddPrevious(bad); err == nil {
			t.Fatal("accepted incompatible report")
		}
	}
}
