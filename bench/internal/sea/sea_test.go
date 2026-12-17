package sea

import (
	"crypto/sha256"
	"fmt"
	"io"
	"testing"
)

func fixture(n int) []int16 {
	pcm := make([]int16, n)
	state := uint32(25)
	for i := range pcm {
		state = state*1664525 + 1013904223
		pcm[i] = int16(state>>16) / 4
	}
	return pcm
}

// SHA-256 of the official SEA browser demo's encoded bytes and decoded
// PCM16LE for fixture(frames*channels) at 48 kHz, CBR 3.0, default settings.
// https://daninet.github.io/sea-codec/codec.wasm (2026-12-14)
// SHA-256 76cf348e9e485d1efe65e6bd403c28805557a6fe6f13209785fd7a724ec43aed
func TestSEAReference(t *testing.T) {
	for _, tc := range []struct {
		channels, frames int
		encoded, decoded string
	}{
		{1, 43, "0c3bb5fc1b775e37f8c7be40407da54ab2f34e307e4c9f0c55f67b0c23f7e784", "f4bc1d0d74f531d69a6365d2340434adb3d787fd703b535a591d6dc4982c169f"},
		{1, 5120, "954d7020f51d75ea097d6501bdf4638b989c22bbdb177c275a3d5ff70d49559c", "fc9b8dadeaea4353d23c6c970e89afb8d2532c68140e73392a56537d2dfc4264"},
		{1, 5133, "da827c0fc389ec0cd382bbdd5b32624b60466f79af48d910e5fefa26f407c82d", "2a5b1298031a6a588ea8737f85c4258b7e6df5843c427926c3524ac5f309beb9"},
		{2, 43, "71796017df783b0b12a8c17b109956f798d0250b84d958377de05033b1ce589d", "9a8c40eeba337262f049be19176450e9d99bb86f7b0e9c6bc8012d7ab0bc51ae"},
		{2, 5120, "de22635007f3c860260acba3c86c68bd4b7e62bd430a1a30b5c759041ce885b4", "fd43997fd970a167ed14227b529b14ebd5739e45967090e2fb48d3306d73037a"},
		{2, 5133, "2965f2c0aa866ed7d96555752bcf62c57b93bca7bfb63e7310b8c1018ba1d0fd", "dad34fca656c80b2426824ab780b9d568caadc13699f5dee7b99969d806241f7"},
	} {
		pcm := fixture(tc.frames * tc.channels)
		data, err := Encode(pcm, 48000, tc.channels)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != tc.encoded {
			t.Errorf("encode %d channels %d frames: %s", tc.channels, tc.frames, got)
		}
		d, err := NewDecoder(data, 48000, tc.channels, tc.frames)
		if err != nil {
			t.Fatal(err)
		}
		var buf [256]int16
		var out []byte
		for len(out) < len(pcm)*2 {
			n, err := d.Read(buf[:128*tc.channels])
			if err != nil || n == 0 {
				t.Fatal(n, err)
			}
			for _, v := range buf[:n] {
				out = le.AppendUint16(out, uint16(v))
			}
		}
		if n, err := d.Read(buf[:]); n != 0 || err != io.EOF {
			t.Fatal(n, err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(out)); got != tc.decoded {
			t.Errorf("decode %d channels %d frames: %s", tc.channels, tc.frames, got)
		}
	}
}

func TestSEAValidation(t *testing.T) {
	data, err := Encode(fixture(34), 48000, 2)
	if err != nil {
		t.Fatal(err)
	}
	for end := 0; end < len(data); end++ {
		if _, err := NewDecoder(data[:end], 48000, 2, 17); err == nil {
			t.Fatal("accepted truncated stream")
		}
	}
	for _, i := range []int{0, 4, 5, 6, 8, 14, 18, 22, 23, 24, 25} {
		data[i] ^= 1
		if _, err := NewDecoder(data, 48000, 2, 17); err == nil {
			t.Fatal("accepted malformed field", i)
		}
		data[i] ^= 1
	}
}

func TestPlaybackAllocations(t *testing.T) {
	data, err := Encode(fixture(2*chunk+2), 44100, 2)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := NewDecoder(data, 44100, 2, chunk+1)
	if err != nil {
		t.Fatal(err)
	}
	var buf [256]int16
	if n, err := initial.Read(buf[:1]); n != 0 || err != io.ErrShortBuffer {
		t.Fatal(n, err)
	}
	if n := testing.AllocsPerRun(20, func() {
		d := *initial
		for {
			n, err := d.Read(buf[:])
			if err == io.EOF {
				break
			}
			if err != nil || n == 0 {
				panic("failed read")
			}
		}
	}); n != 0 {
		t.Fatal("playback allocations", n)
	}
}
