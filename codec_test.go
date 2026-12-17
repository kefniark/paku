package paku_test

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"

	"github.com/kefniark/paku"
)

func TestStandardEncoding(t *testing.T) {
	pcm := make([]int16, 2111)
	for i := range pcm {
		pcm[i] = int16((i%128-64)*257 + (i*73)%139)
	}
	pcm[300] = 31000
	original := slices.Clone(pcm)
	got, err := paku.Encode(pcm, 48000)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pcm, original) || string(got[:8]) != "PAKU\x00\x00\x00\x00" {
		t.Fatal("changed input or wrong layout")
	}
	clip, err := paku.Open(got)
	if err != nil {
		t.Fatal(err)
	}
	if clip.Samples() != len(pcm) || clip.Rate() != 48000 {
		t.Fatal("metadata")
	}
	v, err := clip.At(0)
	if err != nil {
		t.Fatal(err)
	}
	all := make([]int16, len(pcm))
	if v.Read(all) != len(all) || v.Read(all) != 0 {
		t.Fatal("length")
	}
	var dst [128]int16
	// Measure one complete sequence. AllocsPerRun rounds down when
	// averaging, which can hide allocations that occur only occasionally.
	if allocs := testing.AllocsPerRun(1, func() {
		for i := range 128 {
			pos := i * 373 % len(all)
			v, err := clip.At(pos)
			if err != nil {
				t.Fatal(err)
			}
			loop := v
			for p := pos; p < len(all); {
				n := v.Read(dst[:i+1])
				if n == 0 || !slices.Equal(dst[:n], all[p:p+n]) {
					t.Fatal("mono playback")
				}
				p += n
			}
			if v.Read(dst[:]) != 0 || loop.Read(dst[:]) != min(len(dst), len(all)-pos) {
				t.Fatal("mono loop")
			}
		}
	}); allocs != 0 {
		t.Fatalf("allocations %v", allocs)
	}
}

func TestStereoPlayback(t *testing.T) {
	const n = 1153
	pcm := make([]int16, 2*n)
	for i := range n {
		pcm[2*i] = int16((i%97 - 48) * 308)
		pcm[2*i+1] = pcm[2*i]
	}
	b, err := paku.EncodeStereo(pcm, 44100)
	if err != nil {
		t.Fatal(err)
	}
	if b[3]&128 == 0 {
		t.Fatal("expected mid/side for duplicate channels")
	}
	c, err := paku.OpenStereo(b)
	if err != nil {
		t.Fatal(err)
	}
	if c.Rate() != 44100 || c.Samples() != n {
		t.Fatal("metadata")
	}
	v, err := c.At(0)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]int16, len(pcm))
	if v.Read(out) != len(out) || v.Read(out) != 0 {
		t.Fatal("length")
	}
	for i := range n {
		if out[i*2] != out[i*2+1] {
			t.Fatal("nonzero side")
		}
	}
	dst := make([]int16, 257)
	for _, pos := range []int{0, 1, 47, 48, 49, 959, 960, 961, n - 1, n} {
		v, err := c.At(pos)
		if err != nil {
			t.Fatal(err)
		}
		saved := v
		dst[256] = 1234
		if v.Read(dst[:1]) != 0 {
			t.Fatal("odd slot")
		}
		want := min(256, len(out)-2*pos)
		if got := v.Read(dst); got != want || !slices.Equal(dst[:got], out[2*pos:2*pos+got]) || dst[256] != 1234 {
			t.Fatalf("read at %d", pos)
		}
		if saved.Read(dst) != want || !slices.Equal(dst[:want], out[2*pos:2*pos+want]) {
			t.Fatal("restored cursor")
		}
	}
	if _, err := c.At(n + 1); err == nil {
		t.Fatal("past end")
	}
	if _, err := c.At(-1); err == nil {
		t.Fatal("negative position")
	}
	// The same two channels also make a valid left/right packet. Exercise
	// both reconstruction paths, including larger than 128-frame reads.
	lr := bytes.Clone(b)
	lr[3] &^= 128
	direct, err := paku.OpenStereo(lr)
	if err != nil {
		t.Fatal(err)
	}
	var buf [515]int16
	for _, clip := range []*paku.StereoClip{c, direct} {
		if a := testing.AllocsPerRun(1, func() {
			for i := range 128 {
				pos := i * 373 % n
				v, err := clip.At(pos)
				if err != nil {
					t.Fatal(err)
				}
				loop := v
				for left := (n - pos) * 2; left > 0; {
					got := v.Read(buf[:3+4*i])
					if got != min(2+4*i, left) {
						t.Fatal("short stereo playback")
					}
					left -= got
				}
				if v.Read(buf[:]) != 0 || loop.Read(buf[:]) != min(len(buf)-1, (n-pos)*2) {
					t.Fatal("stereo loop")
				}
			}
		}); a != 0 {
			t.Fatalf("stereo allocations %g", a)
		}
	}
	for _, bad := range [][]byte{nil, b[:3], b[:len(b)-1], append(bytes.Clone(b), 0), {255, 255, 255, 255}} {
		if _, err := paku.OpenStereo(bad); err == nil {
			t.Fatal("bad stereo packet accepted")
		}
	}
	second := 4 + int(binary.LittleEndian.Uint32(b)&0x7fffffff)
	for _, idx := range []int{4, second, second + 8, second + 12} {
		bad := bytes.Clone(b)
		bad[idx] ^= 1
		if _, err := paku.OpenStereo(bad); err == nil {
			t.Fatalf("bad stereo field %d", idx)
		}
	}
}

func TestInvalidInput(t *testing.T) {
	for _, rate := range []int{-1, 0, 1 << 24} {
		if _, e := paku.Encode([]int16{1}, rate); e == nil {
			t.Fatal(rate)
		}
	}
	if _, err := paku.Encode(nil, 48000); err == nil {
		t.Fatal("empty")
	}
	if _, err := paku.EncodeStereo([]int16{1}, 48000); err == nil {
		t.Fatal("partial frame")
	}
	if _, err := paku.Open([]byte("PAKU")); err == nil {
		t.Fatal("truncated header")
	}
}

// Exercise stereo reconstruction independently of the encoder's mode choice.
func TestStereoExtremes(t *testing.T) {
	// Include multiple full vectors, a partial vector and a second scratch
	// buffer. Each 48-frame block repeats the most recent sample.
	const frames = 163
	channel := func(seed int16) []byte {
		raw := make([]byte, 114+7*((frames+47)/48))
		copy(raw, "PAKU\x00\x00\x00\x00")
		le := binary.LittleEndian
		le.PutUint32(raw[8:], 48000)
		le.PutUint32(raw[12:], frames)
		le.PutUint16(raw[16:], 8192) // Repeat newest seed with zero residual.
		for i := 48; i < 110; i += 2 {
			le.PutUint16(raw[i:], 1)
		}
		le.PutUint16(raw[112:], uint16(seed))
		return raw
	}
	for _, tt := range []struct {
		a, b int16
		ms   bool
		want [2]int16
	}{
		{32767, -32768, false, [2]int16{32767, -32768}},
		{32767, 32767, true, [2]int16{32767, 0}},
		{-32768, -32768, true, [2]int16{-32768, 0}},
		{32767, -32768, true, [2]int16{-1, 32767}},
		{-32768, 32767, true, [2]int16{-1, -32768}},
	} {
		first := channel(tt.a)
		prefix := uint32(len(first))
		if tt.ms {
			prefix |= 1 << 31
		}
		data := binary.LittleEndian.AppendUint32(nil, prefix)
		data = append(data, first...)
		c, err := paku.OpenStereo(append(data, channel(tt.b)...))
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range []int{1, 7, 8, 9, 15, 16, 17, 31, 32, 33, 47, 48, 49, 127, 128, 129, frames} {
			v, err := c.At(frames - n)
			if err != nil {
				t.Fatal(err)
			}
			var out [2*frames + 1]int16
			out[2*n] = 1234
			if v.Read(out[:2*n+1]) != 2*n || out[2*n] != 1234 {
				t.Fatalf("incorrect output length for %d frames", n)
			}
			for i := range n {
				if got := [2]int16(out[2*i:]); got != tt.want {
					t.Fatalf("%+v frame %d/%d got %v", tt, i, n, got)
				}
			}
		}
	}
}
