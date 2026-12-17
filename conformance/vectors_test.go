// The Go decoder defines the expected output, independent of encoder tuning.
package conformance

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"testing"

	"github.com/kefniark/paku"
)

var update = flag.Bool("update", false, "regenerate the shared Paku decoder vectors")
var le = binary.LittleEndian

// Exercise all 32 gain indices, 8 predictors, partial tails and multiple
// restarts. Two -32768 coefficients and seeds force signed dot-product wrap.
func channel(rate, frames, seed int) []byte {
	data := make([]byte, 110)
	copy(data, "PAKU\x00\x00\x00\x00")
	le.PutUint32(data[8:], uint32(rate))
	le.PutUint32(data[12:], uint32(frames))
	for i, p := range [8][2]int16{{-32768, -32768}, {8192, 0}, {0, 0}, {7104, -4011}, {12288, -4096}, {-211, 770}, {-8192, 4096}, {16384, -8192}} {
		le.PutUint16(data[16+4*i:], uint16(p[0]))
		le.PutUint16(data[18+4*i:], uint16(p[1]))
	}
	for g := 1; g < 32; g++ {
		le.PutUint16(data[48+2*(g-1):], uint16(g*g+seed))
	}
	le.PutUint16(data[108:], 16384)
	for i := 0; 48*i < frames; i++ {
		if i%20 == 0 {
			data = le.AppendUint16(data, uint16(32768+seed+i))
			data = le.AppendUint16(data, uint16(32768+seed+3*i))
		}
		g := (i + seed) % 32
		data = append(data, byte((i%8)<<5|g))
		width := 1
		if g >= 9 {
			width++
		}
		if g >= 21 {
			width++
		}
		for j := 0; j < 6*width; j++ {
			data = append(data, byte(73*j+97*i+seed))
		}
	}
	return data
}

func TestVectors(t *testing.T) {
	check := func(path string, want []byte) {
		t.Helper()
		if *update {
			if err := os.WriteFile(path, want, 0644); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s differs from reference (read error %v)", path, err)
		}
	}
	var manifest bytes.Buffer
	for _, tc := range []struct {
		name                   string
		channels, rate, frames int
	}{
		{"mono", 1, 48000, 1981},
		{"overflow", 1, 44100, 1},
		{"stereo", 2, 44100, 1920},
		{"midside", 2, 48000, 1981},
	} {
		raw := channel(tc.rate, tc.frames, 0)
		pcm := make([]int16, tc.frames*tc.channels)
		if tc.channels == 1 {
			c, err := paku.Open(raw)
			if err != nil {
				t.Fatal(err)
			}
			v, err := c.At(0)
			if err != nil || v.Read(pcm) != len(pcm) {
				t.Fatal("mono read")
			}
		} else {
			prefix := uint32(len(raw))
			if tc.name == "midside" {
				prefix |= 1 << 31
			}
			raw = append(le.AppendUint32(nil, prefix), raw...)
			raw = append(raw, channel(tc.rate, tc.frames, 7)...)
			c, err := paku.OpenStereo(raw)
			if err != nil {
				t.Fatal(err)
			}
			v, err := c.At(0)
			if err != nil || v.Read(pcm) != len(pcm) {
				t.Fatal("stereo read")
			}
		}
		var buf bytes.Buffer
		if err := binary.Write(&buf, le, pcm); err != nil {
			t.Fatal(err)
		}
		check("vectors/"+tc.name+".paku", raw)
		check("vectors/"+tc.name+".pcm", buf.Bytes())
		fmt.Fprintln(&manifest, tc.name, tc.channels, tc.rate, tc.frames)
	}
	check("vectors/index.txt", manifest.Bytes())
}
