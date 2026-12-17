package paku

import (
	"slices"
	"testing"
	"unsafe"
)

// Rotate the codes each time a width repeats to cover every bit alignment.
// Zero predictors make the expected result independent of reconstructed history.
func fixture(n int) ([]byte, []int16) {
	raw := make([]byte, 110)
	copy(raw, signature)
	le.PutUint32(raw[8:], 48000)
	le.PutUint32(raw[12:], uint32(n))
	for i := 0; i < 31; i++ {
		le.PutUint16(raw[48+i*2:], 4)
	}
	out := make([]int16, n)
	for i := 0; i < n; i += 48 {
		if i%960 == 0 {
			raw = append(raw, 0, 0, 0, 0)
		}
		width := i/48%3 + 1
		raw = append(raw, [3]byte{8, 9, 31}[width-1])
		var word uint32
		var bits int
		for k := 0; k < 48; k++ {
			code := (k + i/(3*48)) % (1 << width)
			if i+k < n {
				out[i+k] = [8]int16{3, -3, 11, -11, 19, -19, 28, -28}[code]
			}
			word |= uint32(code) << bits
			bits += width
			if bits >= 8 {
				raw = append(raw, byte(word))
				word >>= 8
				bits -= 8
			}
		}
	}
	return slices.Clip(raw), out
}

func TestTagWidths(t *testing.T) {
	// The encoder reserves gain zero for exact prediction and partitions
	// the remaining gains by width. Predictor bits must not affect width.
	for tag := range 256 {
		gain := tag & 31
		want := 1
		for want < 3 && gain >= gainBands[want] {
			want++
		}
		if got := widthFor(byte(tag)); got != want {
			t.Fatalf("tag %#02x has width %d, encoder expects %d", tag, got, want)
		}
	}
}

func TestPredictorOverflow(t *testing.T) {
	// Paku adds the products in int32 before shifting. With both
	// coefficients and seeds at -32768, the sum wraps from 2^31 to -2^31.
	raw, _ := fixture(1)
	for _, off := range []int{16, 18, headerSize, headerSize + 2} {
		le.PutUint16(raw[off:], 0x8000)
	}
	raw[headerSize+4] = 0 // Predictor zero, no residual.
	c, err := Open(raw)
	if err != nil {
		t.Fatal(err)
	}
	v, err := c.At(0)
	if err != nil {
		t.Fatal(err)
	}
	var out [1]int16
	if n := v.Read(out[:]); n != 1 || out[0] != -32768 {
		t.Fatalf("read %d samples, got %d, want one sample at -32768", n, out[0])
	}
}

func TestPlayback(t *testing.T) {
	for _, n := range []int{1, 47, 48, 49, 96, 144, 959, 960, 961, 3839, 3840, 3841, 7693} {
		raw, want := fixture(n)
		c, err := Open(raw)
		if err != nil {
			t.Fatal(err)
		}
		if want := (n + 959) / 960; len(c.offsets) != want {
			t.Fatalf("%d samples: got %d restart offsets, want %d", n, len(c.offsets), want)
		}
		v, err := c.At(0)
		if err != nil {
			t.Fatal(err)
		}
		var dst [137]int16
		for pos := 0; pos < n; {
			got := v.Read(dst[:min(1+pos%137, n-pos)])
			if got == 0 || !slices.Equal(dst[:got], want[pos:pos+got]) {
				t.Fatalf("read at %d/%d", pos, n)
			}
			pos += got
		}
		for _, pos := range []int{0, 1, 47, 48, 49, 87, 959, 960, 961, 3839, 3840, 3841, n - 1, n} {
			if pos > n {
				continue
			}
			u, e := c.At(pos)
			if e != nil {
				t.Fatal(e)
			}
			saved := u
			for _, cursor := range []*Voice{&u, &saved} {
				count := cursor.Read(dst[:])
				if count != min(n-pos, len(dst)) || !slices.Equal(dst[:count], want[pos:pos+count]) {
					t.Fatalf("seek %d/%d", pos, n)
				}
			}
		}
		if _, e := c.At(-1); e == nil {
			t.Fatal("negative")
		}
		if _, e := c.At(n + 1); e == nil {
			t.Fatal("past end")
		}
	}
}

func TestValidation(t *testing.T) {
	data, _ := fixture(1057)
	reject := func(b []byte) {
		t.Helper()
		if _, err := Open(b); err == nil {
			t.Fatal("accepted invalid packet")
		}
	}
	for n := 0; n < len(data); n++ {
		reject(data[:n])
	}
	reject(append(slices.Clone(data), 0))
	for i := 0; i < 8; i++ {
		bad := slices.Clone(data)
		bad[i] ^= 1
		reject(bad)
	}
	for _, off := range []int{8, 12, 48, 108} {
		for _, x := range []uint16{0, 65535} {
			b := slices.Clone(data)
			if off < 16 {
				le.PutUint32(b[off:], uint32(x)<<16)
			} else {
				le.PutUint16(b[off:], x)
			}
			reject(b)
		}
	}
	// Widen the final two-bit block without supplying the extra bytes.
	data[len(data)-13] = 31
	reject(data)
}

func TestHeaderLimits(t *testing.T) {
	raw, _ := fixture(1)
	for _, tc := range []struct {
		rate uint32
		gain uint16
		ok   bool
	}{
		{1, 1, true},
		{maxRate, 16384, true},
		{maxRate + 1, 16384, false},
		{maxRate, 16385, false},
	} {
		le.PutUint32(raw[8:], tc.rate)
		le.PutUint16(raw[48:], tc.gain)
		if _, err := Open(raw); (err == nil) != tc.ok {
			t.Fatalf("rate %d, gain %d: want valid=%t, got %v", tc.rate, tc.gain, tc.ok, err)
		}
	}
}

func TestVoiceMemory(t *testing.T) {
	t.Logf("cursor %d B, shared clip %d B before index", unsafe.Sizeof(Voice{}), unsafe.Sizeof(Clip{}))
	raw, _ := fixture(group + 128)
	c, e := Open(raw)
	if e != nil {
		t.Fatal(e)
	}
	var dst [128]int16
	if a := testing.AllocsPerRun(1, func() {
		for range 100 {
			v, err := c.At(group - 1)
			if err != nil || v.Read(dst[:]) != len(dst) {
				t.Fatal("seek across index boundary")
			}
		}
	}); a != 0 {
		t.Fatal(a)
	}
}
