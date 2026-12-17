package paku

import (
	"crypto/sha256"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"testing"
)

// Captured from the six-candidate search for one- and two-bit blocks.
// Integer PCM and a partial block cover headers, seeds and padding.
// Gain clustering can round differently on amd64 and amd64/v3.
func TestEncoderPacketBytes(t *testing.T) {
	for _, tc := range []struct {
		name              string
		rate              int
		want, wantAMD64v3 string
	}{
		{"mono-shaped", 44100,
			"2cc30bb03f4d3e3f19a4402b1e59b276bcdc9ade85931fb429ba2f2a843ca18f",
			"db94ee962751ee1d47998e5327426eec98f01e32e4815627095bd8aa49b148da",
		},
		{"mono", 32000,
			"6e282170430bce7fcbf82cede4aa119c64adf0a0acf9a87842110eebc5e4d3ef",
			"fbf1702328bc9aba64fe4bc2e0555fd9e543ac4e3ba436b464f3ee55f45f698c",
		},
		{"left-right", 48000,
			"a61ca79f4f516fce5a895c3286bede433fe81f8800d88a4f20528ed647b1ca9d",
			"0b64ccb1ead8e61a88ec614bd7e5d90f6fa26c95ca97a71de4ee3b79bc0dcae1",
		},
		{"mid-side", 44100,
			"7d10c2c099ffafde5af56c4c5142c4d7a5274965476a41508926e4546b4fef46",
			"6390b3e1ee1ae4f9ca5f3d9a1a88ca7110ba9b4c62ef180782e2493d8ed41935",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seed uint32 = 73
			sample := func() int16 { seed = seed*1664525 + 1013904223; return int16(seed >> 16) }
			var pcm []int16
			for range group + block + 13 {
				x := sample()
				pcm = append(pcm, x)
				switch tc.name {
				case "left-right":
					pcm = append(pcm, sample())
				case "mid-side":
					pcm = append(pcm, x/2+sample()/8)
				}
			}
			encode := Encode
			if tc.name == "left-right" || tc.name == "mid-side" {
				encode = EncodeStereo
			}
			b, err := encode(pcm, tc.rate)
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprintf("%x", sha256.Sum256(b)); got != tc.want && got != tc.wantAMD64v3 {
				t.Fatalf("unexpected packet SHA-256 %s", got)
			}
		})
	}
}

func TestConcurrentEncode(t *testing.T) {
	pcm := signal(2*group + block)
	previous := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(previous)
	want, err := Encode(pcm, 48000)
	if err != nil {
		t.Fatal(err)
	}

	runtime.GOMAXPROCS(4)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			got, err := Encode(pcm, 48000)
			if err != nil {
				t.Error(err)
			} else if !slices.Equal(got, want) {
				t.Error("parallel output differs from serial output")
			}
		})
	}
	wg.Wait()
	if n := searchWorkers.Load(); n != 0 {
		t.Fatalf("%d search workers still reserved", n)
	}
}

func TestStereoTrainingGroups(t *testing.T) {
	// With 99 complete groups, training takes every other group. The
	// incomplete tail must not change the selection or split a frame.
	pcm := make([]int16, 2*(2*pool-group+37))
	for i := range pcm {
		pcm[i] = int16(i)
	}
	got := trainingPCM(pcm, 2)
	if len(got) != 2*pool {
		t.Fatalf("got %d training samples", len(got))
	}
	for i := range pool / group {
		start := 4 * i * group
		if !slices.Equal(got[2*i*group:2*(i+1)*group], pcm[start:start+2*group]) {
			t.Fatalf("training group %d differs from source group %d", i, 2*i)
		}
	}
}

func signal(n int) []int16 {
	pcm := make([]int16, n)
	var noise uint32 = 7
	for i := range pcm {
		noise = noise*1664525 + 1013904223
		x := float64(i)
		v := 15000*math.Sin(.03*x+.000004*x*x) + 4000*math.Sin(.081*x)
		if i%4096 < 256 {
			v += float64(int16(noise>>16)) / 3
		}
		pcm[i] = int16(v)
	}
	return pcm
}

func TestStereoPoolsAndWorkers(t *testing.T) {
	const frames = pool + group + 37
	pcm := signal(2 * frames)
	original := slices.Clone(pcm)
	previous := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(previous)
	packet, err := EncodeStereo(pcm, 44100)
	if err != nil {
		t.Fatal(err)
	}
	checkSize(t, len(packet), frames, 2)
	runtime.GOMAXPROCS(4)
	other, err := EncodeStereo(pcm, 44100)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(packet, other) || !slices.Equal(pcm, original) {
		t.Fatal("worker count changed the packet or encoder modified its input")
	}
	clip, err := OpenStereo(packet)
	if err != nil {
		t.Fatal(err)
	}
	if clip.Rate() != 44100 || clip.Samples() != frames {
		t.Fatal("wrong clip metadata")
	}
	v, err := clip.At(0)
	if err != nil {
		t.Fatal(err)
	}
	dst := make([]int16, len(pcm))
	if v.Read(dst) != len(dst) {
		t.Fatal("short stereo decode")
	}
	v, err = clip.At(pool - 1)
	if err != nil {
		t.Fatal(err)
	}
	tail := make([]int16, 2*(frames-pool+1))
	if v.Read(tail) != len(tail) || !slices.Equal(tail, dst[2*(pool-1):]) {
		t.Fatal("seek changed stereo audio at pool boundary")
	}
}

func TestStereoEdges(t *testing.T) {
	for _, a := range [][]int16{nil, {1}, {1, 2, 3}} {
		if _, err := EncodeStereo(a, 48000); err == nil {
			t.Fatal("accepted incomplete stereo input")
		}
	}
	for _, rate := range []int{0, maxRate + 1} {
		if _, err := EncodeStereo([]int16{0, 0}, rate); err == nil {
			t.Fatal("accepted invalid rate")
		}
	}
	for _, n := range []int{1, group + 1, 2 * group} {
		pcm := make([]int16, 2*n)
		packet, err := EncodeStereo(pcm, 48000)
		if err != nil {
			t.Fatal(err)
		}
		if len(packet) != 4+2*(headerSize+4*((n+group-1)/group)+7*((n+block-1)/block)) {
			t.Fatal("spent upgrades on silence")
		}
		c, err := OpenStereo(packet)
		if err != nil {
			t.Fatal(err)
		}
		v, err := c.At(0)
		if err != nil {
			t.Fatal(err)
		}
		dst := make([]int16, len(pcm))
		if v.Read(dst) != len(dst) || !slices.Equal(dst, pcm) {
			t.Fatal("non-silent output")
		}
	}
}

func TestMonoSizesAndWorkers(t *testing.T) {
	for _, tc := range []struct{ n, rate int }{{0, 48000}, {1, 0}, {1, maxRate + 1}} {
		if _, err := Encode(make([]int16, tc.n), tc.rate); err == nil {
			t.Fatal("accepted invalid mono input")
		}
	}
	previous := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(previous)
	for _, n := range []int{1, block - 1, block, group + 1, pool + group + 17} {
		pcm := signal(n)
		original := slices.Clone(pcm)
		runtime.GOMAXPROCS(1)
		data, err := Encode(pcm, 48000)
		if err != nil {
			t.Fatal(err)
		}
		checkSize(t, len(data), n, 1)
		runtime.GOMAXPROCS(4)
		other, err := Encode(pcm, 48000)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(original, pcm) || !slices.Equal(data, other) {
			t.Fatalf("input or packet changed for %d samples", n)
		}
		c, err := Open(data)
		if err != nil {
			t.Fatal(err)
		}
		v, err := c.At(0)
		if err != nil {
			t.Fatal(err)
		}
		if c.Samples() != n || c.Rate() != 48000 || v.Read(make([]int16, n)) != n {
			t.Fatal("bad mono clip")
		}
	}
}

// A long identical-channel file can afford more upgrades than the mid
// stream can spend. The unused bytes must never add noise to the side.
func TestDuplicateStereoPools(t *testing.T) {
	const n = 2*pool + 17
	pcm := make([]int16, 2*n)
	for i, x := range signal(n) {
		pcm[2*i], pcm[2*i+1] = x, x
	}
	data, err := EncodeStereo(pcm, 48000)
	if err != nil {
		t.Fatal(err)
	}
	clip, err := OpenStereo(data)
	if err != nil {
		t.Fatal(err)
	}
	if !clip.midSide {
		t.Fatal("expected mid/side")
	}
	voice, err := clip.At(0)
	if err != nil {
		t.Fatal(err)
	}
	dst := make([]int16, 2*n)
	if voice.Read(dst) != len(dst) {
		t.Fatal("short duplicate stereo decode")
	}
	for i := range n {
		if dst[2*i] != dst[2*i+1] {
			t.Fatalf("unequal channels at frame %d", i)
		}
	}
}
