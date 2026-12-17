package qoa

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"testing"
)

// Scale 15, residuals +14336 then -14336, zero initial weights.
func TestDecodeVector(t *testing.T) {
	data := make([]byte, 40)
	copy(data, "qoaf")
	be.PutUint32(data[4:], 2)
	be.PutUint32(data[8:], 1<<24|48000)
	be.PutUint16(data[12:], 2)
	be.PutUint16(data[14:], 32)
	data[32], data[33] = 0xfd, 0xc0
	d, err := NewDecoder(data, 48000, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	var out [2]int16
	if n, err := d.Read(out[:]); n != 2 || err != nil || out != [2]int16{14336, -12768} {
		t.Fatal(out, n, err)
	}
}

// Packet and PCM hashes from the original streaming implementation.
// The partial second frame exercises checkpoint truncation and padding.
func TestFile(t *testing.T) {
	const frames = 5120 + 3
	pcm := make([]int16, frames*2)
	for i := range pcm {
		pcm[i] = int16(i * 123)
	}
	for _, tc := range []struct {
		mode            Mode
		packet, decoded string
	}{
		{Greedy, "4165f3d16ad452306710e2e67732fc08e8a85d836a96d723e22e6b8a879325a5", "c0d06d5124603690c165eeb878302fefd451deefb26dcfbdb0d9a92906b64778"},
		{Search, "4c63fc9f9b738b97f87c4d1e3e7835f0417dc86705a2d791f61a0546937dd72b", "4d7658ac9366c19cbaa0559ec3f58b0a74797ae082a17de81a1fbbfeb382fba0"},
	} {
		data, err := Encode(pcm, 48000, 2, tc.mode)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != tc.packet {
			t.Fatalf("mode %d packet hash %s", tc.mode, got)
		}
		d, err := NewDecoder(data, 48000, 2, frames)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]int16, len(pcm))
		if n, err := d.Read(out); n != len(out) || err != nil {
			t.Fatal(n, err)
		}
		h := sha256.New()
		if err := binary.Write(h, binary.LittleEndian, out); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%x", h.Sum(nil)); got != tc.decoded {
			t.Fatalf("mode %d PCM hash %s", tc.mode, got)
		}
	}
}

func encodedQOA(t testing.TB, mode Mode, channels, frames int) []byte {
	t.Helper()
	pcm := make([]int16, channels*frames)
	for i := range pcm {
		pcm[i] = int16(i*2713 + i*i*7)
	}
	data, err := Encode(pcm, 48000, channels, mode)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMemoryQOA(t *testing.T) {
	for _, channels := range []int{1, 2} {
		for _, frames := range []int{1, 19, 20, 21, 5119, 5120, 5121, 10267} {
			data := encodedQOA(t, Greedy, channels, frames)
			initial, err := NewDecoder(data, 48000, channels, frames)
			if err != nil {
				t.Fatal(err)
			}
			// Compare arbitrary read sizes to one uninterrupted decode.
			full := *initial
			want := make([]int16, frames*channels)
			if n, err := full.Read(want); err != nil || n != len(want) {
				t.Fatal(n, err)
			}
			var buf [2 * 129]int16
			for _, stride := range []int{1, 19, 20, 21, 128, 129} {
				d := *initial
				if channels == 2 {
					if n, err := d.Read(buf[:1]); n != 0 || err != io.ErrShortBuffer {
						t.Fatal(n, err)
					}
				}
				for pos := 0; pos < len(want); {
					n, err := d.Read(buf[:stride*channels])
					if err != nil || n != min(stride*channels, len(want)-pos) || !slices.Equal(buf[:n], want[pos:pos+n]) {
						t.Fatalf("%d channels, %d frames, stride %d, offset %d: n=%d, err=%v", channels, frames, stride, pos, n, err)
					}
					pos += n
				}
				if n, err := d.Read(buf[:]); n != 0 || err != io.EOF {
					t.Fatal(n, err)
				}
			}
			if a := testing.AllocsPerRun(5, func() {
				d := *initial
				for {
					_, err := d.Read(buf[:])
					if err == io.EOF {
						break
					}
					if err != nil {
						panic(err)
					}
				}
			}); a != 0 {
				t.Fatalf("QOA playback allocated %g times", a)
			}
		}
	}
}

func TestMemoryQOAValidation(t *testing.T) {
	b := encodedQOA(t, Search, 2, 5121)
	reject := func(data []byte) {
		t.Helper()
		if _, err := NewDecoder(data, 48000, 2, 5121); err == nil {
			t.Fatal("accepted malformed QOA")
		}
	}
	for i := range b {
		reject(b[:i])
	}
	reject(append(bytes.Clone(b), 0))
	second := 8 + 8 + 2*(16+256*8)
	for _, i := range []int{0, 7, 8, 11, 12, 15, second, second + 1, second + 5, second + 7, len(b) - 9, len(b) - 1} {
		b[i] ^= 1
		reject(b)
		b[i] ^= 1
	}
}
