package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/kefniark/paku"
	"github.com/kefniark/paku/cmd/paku/wav"
)

func TestStandardComparison(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	f := wav.Format{Channels: 1, Rate: 44100, Samples: 257}
	pcm := make([]int16, f.Samples)
	for i := range pcm {
		pcm[i] = int16(i * 101)
	}
	if err := listen(src, "input.wav", "source", f, pcm); err != nil {
		t.Fatal(err)
	}
	if err := compare(filepath.Join(src, "input.source.wav"), out, false); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(out)
	if err != nil || len(files) != 3 {
		t.Fatalf("expected three renders, got %v, %v", files, err)
	}
	_, want, err := roundTrip(f, pcm)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"original", "QOA", "Paku"} {
		b, err := os.ReadFile(filepath.Join(out, "input.source."+name+".wav"))
		if err != nil {
			t.Fatal(err)
		}
		format, got, err := wav.Parse(b)
		if err != nil || format != f || name == "Paku" && !slices.Equal(got, want) {
			t.Fatalf("bad %s render", name)
		}
	}
}

func TestStereoComparison(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	f := wav.Format{Channels: 2, Rate: 48000, Samples: 513}
	pcm := make([]int16, 2*f.Samples)
	for i := range len(pcm) / 2 {
		pcm[2*i] = int16(i * 151)
		pcm[2*i+1] = int16(i*151 - i%41)
	}
	data, err := paku.EncodeStereo(pcm, f.Rate)
	if err != nil {
		t.Fatal(err)
	}
	clip, err := paku.OpenStereo(data)
	if err != nil {
		t.Fatal(err)
	}
	voice, err := clip.At(0)
	if err != nil {
		t.Fatal(err)
	}
	want := make([]int16, len(pcm))
	if voice.Read(want) != len(want) {
		t.Fatal("incomplete stereo decode")
	}
	size, got, err := roundTrip(f, pcm)
	if err != nil || size != len(data) || !slices.Equal(got, want) {
		t.Fatalf("expected complete stereo packet of %d bytes, got %d (%v)", len(data), size, err)
	}
	if err := listen(src, "track.wav", "source", f, pcm); err != nil {
		t.Fatal(err)
	}
	if err := compare(filepath.Join(src, "track.source.wav"), out, true); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"original", "QOA", "QOA-search", "Paku"} {
		render, err := os.ReadFile(filepath.Join(out, "track.source."+name+".wav"))
		if err != nil {
			t.Fatal(err)
		}
		format, samples, err := wav.Parse(render)
		if err != nil || format != f || name == "Paku" && !slices.Equal(samples, want) {
			t.Fatalf("bad stereo %s render", name)
		}
	}
}

func TestListeningRenders(t *testing.T) {
	dir := t.TempDir()
	f := wav.Format{Channels: 2, Rate: 48000, Samples: 3}
	pcm := []int16{0, 7, 32767, -32768, -4, 103}
	if err := listen(dir, "test.wav", "original", f, pcm); err != nil {
		t.Fatal(err)
	}
	if err := listen(dir, "test.wav", "original", f, pcm); err == nil {
		t.Fatal("overwrote render")
	}
	data, err := os.ReadFile(filepath.Join(dir, "test.original.wav"))
	if err != nil {
		t.Fatal(err)
	}
	got, samples, err := wav.Parse(data)
	if err != nil || got != f || !slices.Equal(pcm, samples) {
		t.Fatalf("round trip %v %v %v", got, samples, err)
	}
	for end := 0; end < len(data); end++ {
		if _, _, err := wav.Parse(data[:end]); err == nil {
			t.Fatal("truncated WAV")
		}
	}
}

func TestLowBand(t *testing.T) {
	f := wav.Format{Channels: 2, Rate: 48000, Samples: 512}
	pcm := make([]int16, 2*f.Samples)
	lo, hi := slices.Clone(pcm), slices.Clone(pcm)
	for i := range pcm {
		pcm[i] = 10000
		if i%2 != 0 {
			pcm[i] = -10000
		}
		lo[i] = pcm[i] + 100
		hi[i] = pcm[i] + 100
		if i%4 >= 2 {
			hi[i] = pcm[i] - 100
		}
	}
	if lowSNR(f, pcm, lo) < 39.99 || lowSNR(f, pcm, lo) > 40.01 || lowSNR(f, pcm, hi) < 60 {
		t.Fatal("unexpected low-band rejection or channel mixing")
	}
}

func TestCountedWAVPadding(t *testing.T) {
	var b [48]byte
	copy(b[:], "RIFF")
	le.PutUint32(b[4:], 40)
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 1)
	le.PutUint32(b[24:], 44100)
	le.PutUint32(b[28:], 132300)
	le.PutUint16(b[32:], 3)
	le.PutUint16(b[34:], 24)
	copy(b[36:], "data")
	le.PutUint32(b[40:], 4)
	b[45] = 3
	_, pcm, err := wav.Parse(b[:])
	if err != nil || !slices.Equal(pcm, []int16{3}) {
		t.Fatal(pcm, err)
	}
	b[47] = 1
	if _, _, err := wav.Parse(b[:]); err == nil {
		t.Fatal("accepted nonzero partial sample")
	}
}
