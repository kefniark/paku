package mp3

import (
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os/exec"
	"slices"
	"testing"
)

func encodeFixture(t *testing.T, pcm []int16, rate, channels int) []byte {
	t.Helper()
	if _, err := exec.LookPath("lame"); err != nil {
		t.Skip("LAME is required for the MP3 round-trip test")
	}
	data, err := Encode(pcm, rate, channels)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decodeFixture(t *testing.T, data []byte, rate, channels, frames, buffer int) []int16 {
	t.Helper()
	d, err := NewDecoder(data, rate, channels, frames)
	if err != nil {
		t.Fatal(err)
	}
	var out []int16
	buf := make([]int16, channels*buffer)
	for len(out) < frames*channels {
		n, err := d.Read(buf)
		if err != nil || n != min(len(buf), frames*channels-len(out)) {
			t.Fatalf("read %d, %v", n, err)
		}
		out = append(out, buf[:n]...)
	}
	if n, err := d.Read(buf); n != 0 || err != io.EOF {
		t.Fatalf("at end %d, %v", n, err)
	}
	return out
}

func TestAlignment(t *testing.T) {
	const frames = 13003
	for _, rate := range []int{32000, 44100, 48000} {
		for _, channels := range []int{1, 2} {
			t.Run(fmt.Sprintf("%dHz_%dch", rate, channels), func(t *testing.T) {
				// Independent reproducible broadband channels make a one-sample slip,
				// channel swap, or untrimmed metadata frame easy to detect.
				rng := rand.New(rand.NewSource(177))
				pcm := make([]int16, frames*channels)
				for i := range pcm {
					pcm[i] = int16(rng.Intn(12001) - 6000)
				}
				data := encodeFixture(t, pcm, rate, channels)
				got := decodeFixture(t, data, rate, channels, frames, 128)
				if !slices.Equal(got, decodeFixture(t, data, rate, channels, frames, 233)) {
					t.Fatal("callback size changed playback")
				}
				for c := 0; c < channels; c++ {
					var energy, sum int64
					for i := 1200; i < frames-1200; i++ {
						j := i*channels + c
						energy += int64(pcm[j]) * int64(pcm[j])
						sum += int64(pcm[j]) * int64(got[j])
					}
					if sum < energy/4 {
						t.Fatalf("channel %d has low zero-lag correlation: %d / %d", c, sum, energy)
					}
					for _, shift := range []int{-1152, -1105, -2, -1, 1, 2, 1105, 1152} {
						var shifted int64
						for i := 1200; i < frames-1200; i++ {
							shifted += int64(pcm[i*channels+c]) * int64(got[(i+shift)*channels+c])
						}
						if shifted >= sum {
							t.Fatalf("channel %d shift %d correlates better than zero", c, shift)
						}
					}
				}
			})
		}
	}
}

func TestShortTail(t *testing.T) {
	for _, frames := range []int{1, 47, 48, 1151, 1152, 1153} {
		data := encodeFixture(t, make([]int16, frames*2), 48000, 2)
		decodeFixture(t, data, 48000, 2, frames, 128)
	}
}

func TestInvalidProfile(t *testing.T) {
	if _, err := Encode([]int16{1}, 44100, 2); err == nil {
		t.Fatal("partial stereo frame accepted")
	}
	if _, err := Encode([]int16{1}, 22050, 1); err == nil {
		t.Fatal("unsupported rate accepted")
	}
	if _, err := NewDecoder([]byte{0xff}, 44100, 2, 1); err == nil {
		t.Fatal("short header accepted")
	}
	data := encodeFixture(t, make([]int16, 4096), 44100, 2)
	if _, err := NewDecoder(data, 48000, 2, 2048); err == nil {
		t.Fatal("incorrect sample rate accepted")
	}
	if _, err := NewDecoder(data, 44100, 1, 2048); err == nil {
		t.Fatal("incorrect channel count accepted")
	}
	d, err := NewDecoder(data[:len(data)/2], 44100, 2, 2048)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Read(make([]int16, 3)); err != io.ErrShortBuffer {
		t.Fatal("partial buffer accepted")
	}
	if _, err := d.Read(make([]int16, 4096)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncation: %v", err)
	}
}
