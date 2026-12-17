package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/kefniark/paku"
)

func writeWAV(t *testing.T, name string, channels, width int, pcm []int16) {
	t.Helper()
	size := width * len(pcm)
	data := make([]byte, 44+size+size%2)
	le := binary.LittleEndian
	copy(data, "RIFF")
	le.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	le.PutUint32(data[16:], 16)
	le.PutUint16(data[20:], 1)
	le.PutUint16(data[22:], uint16(channels))
	le.PutUint32(data[24:], 44100)
	le.PutUint32(data[28:], uint32(44100*channels*width))
	le.PutUint16(data[32:], uint16(channels*width))
	le.PutUint16(data[34:], uint16(8*width))
	copy(data[36:], "data")
	le.PutUint32(data[40:], uint32(size))
	for i, v := range pcm {
		p := data[44+i*width:]
		for j := range width - 2 {
			p[j] = 0x9b
		}
		le.PutUint16(p[width-2:], uint16(v))
	}
	if err := os.WriteFile(name, data, 0644); err != nil {
		t.Fatal(err)
	}
}

func checkPacket(t *testing.T, name string, pcm []int16, stereo bool) {
	t.Helper()
	encode := paku.Encode
	if stereo {
		encode = paku.EncodeStereo
	}
	want, err := encode(pcm, 44100)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, got) {
		t.Fatalf("%s differs from Go encoder", name)
	}
}

func TestEncode(t *testing.T) {
	t.Chdir(t.TempDir())
	pcm := []int16{-32768, -1, 0, 1, 32767}
	writeWAV(t, "click.wav", 1, 3, pcm)
	var log bytes.Buffer
	if err := run([]string{"encode", "click.wav"}, nil, &log); err != nil {
		t.Fatal(err)
	}
	checkPacket(t, "click.paku", pcm, false)
	if !strings.Contains(log.String(), "mono, 44100 Hz") {
		t.Fatal(log.String())
	}
	writeWAV(t, "click.wav", 1, 2, pcm[1:])
	if err := run([]string{"encode", "click.wav"}, nil, io.Discard); err == nil {
		t.Fatal("overwrote file")
	}
	checkPacket(t, "click.paku", pcm, false)
	if err := run([]string{"encode", "click.wav", "--force"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	checkPacket(t, "click.paku", pcm[1:], false)
	if err := run([]string{"encode", "-o", "out/other.paku", "click.wav"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	checkPacket(t, "out/other.paku", pcm[1:], false)
}

func TestDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("sounds/ui", 0755); err != nil {
		t.Fatal(err)
	}
	mono := []int16{-42, 18, 2134}
	stereo := []int16{123, 45, -67, 89, -30000, 23456}
	writeWAV(t, "sounds/ui/hit.WAV", 1, 2, mono)
	writeWAV(t, "sounds/hit.wav", 2, 4, stereo)
	if err := os.WriteFile("sounds/notes.txt", nil, 0644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	if err := run([]string{"encode", "sounds/", "--output", "assets/"}, nil, &log); err != nil {
		t.Fatal(err)
	}
	checkPacket(t, "assets/ui/hit.paku", mono, false)
	checkPacket(t, "assets/hit.paku", stereo, true)
	if !strings.Contains(log.String(), "stereo") || strings.Count(log.String(), " -> ") != 2 {
		t.Fatal(log.String())
	}
}

func TestRejectInvalidInput(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("broken.wav", []byte("RIFF"), 0644); err != nil {
		t.Fatal(err)
	}
	writeWAV(t, "surround.wav", 3, 2, []int16{1, 2, 3})
	for _, args := range [][]string{
		nil, {"encode"}, {"encode", ""}, {"decode", "broken.wav"},
		{"encode", "missing.wav"}, {"encode", "surround.wav"},
		{"encode", "broken.wav", "--force"},
		{"encode", "broken.wav", "-o", "broken.wav", "--force"},
		{"encode", "broken.wav", "--quality", "2"},
	} {
		if err := run(args, nil, io.Discard); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	files, err := os.ReadDir(".")
	if err != nil || len(files) != 2 {
		t.Fatalf("unexpected output %v %v", files, err)
	}
}

func TestBatchFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("sounds", 0755); err != nil {
		t.Fatal(err)
	}
	args := []string{"encode", "sounds", "--output", "assets", "--force"}
	if err := run(args, nil, io.Discard); err == nil {
		t.Fatal("accepted empty folder")
	}
	pcm := []int16{42, -200, 300}
	writeWAV(t, "sounds/a.wav", 1, 2, pcm)
	writeWAV(t, "sounds/b.wav", 1, 2, pcm)
	if err := run(args, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	writeWAV(t, "sounds/a.wav", 1, 2, pcm[1:])
	if err := os.WriteFile("sounds/b.wav", nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := run(args, nil, io.Discard); err == nil || !strings.Contains(err.Error(), "b.wav") {
		t.Fatalf("expected failing filename, got %v", err)
	}
	checkPacket(t, "assets/a.paku", pcm[1:], false)
	checkPacket(t, "assets/b.paku", pcm, false)
}

func TestHelp(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"encode", "-h"}} {
		var output bytes.Buffer
		if err := run(args, nil, &output); err != nil || output.String() != usage {
			t.Fatalf("help: %v %s", err, output.String())
		}
	}
}

func TestPipes(t *testing.T) {
	t.Chdir(t.TempDir())
	pcm := []int16{1200, -267, 32000, -1908, 250, 9}
	writeWAV(t, "clip.wav", 2, 2, pcm)
	file, err := os.ReadFile("clip.wav")
	if err != nil {
		t.Fatal(err)
	}
	want, err := paku.EncodeStereo(pcm, 44100)
	if err != nil {
		t.Fatal(err)
	}

	// Non-seekable FFmpeg output has unknown RIFF and data sizes.
	// Include an odd-length metadata chunk and its alignment byte.
	stream := slices.Insert(slices.Clone(file), 36, []byte("JUNK\x03\x00\x00\x00abc\x00")...)
	binary.LittleEndian.PutUint32(stream[4:], 0xffffffff)
	binary.LittleEndian.PutUint32(stream[52:], 0xffffffff)
	for _, tc := range []struct {
		args  []string
		input []byte
	}{
		{[]string{"encode", "-"}, stream},
		{[]string{"encode", "-", "-o", "-"}, file},
		{[]string{"encode", "clip.wav", "--output", "-"}, nil},
	} {
		var out bytes.Buffer
		if err := run(tc.args, iotest.OneByteReader(bytes.NewReader(tc.input)), &out); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out.Bytes(), want) {
			t.Errorf("%v: stdout differs from encoded packet", tc.args)
		}
	}

	args := []string{"encode", "-", "-o", "assets/clip.paku"}
	if err := run(args, bytes.NewReader(stream), io.Discard); err != nil {
		t.Fatal(err)
	}
	checkPacket(t, "assets/clip.paku", pcm, true)
	if err := run(args, bytes.NewReader(stream), io.Discard); err == nil {
		t.Fatal("overwrote piped output")
	}

	for _, raw := range [][]byte{nil, file[:len(file)-4], stream[:56], stream[:len(stream)-1]} {
		var out bytes.Buffer
		if err := run([]string{"encode", "-"}, bytes.NewReader(raw), &out); err == nil || out.Len() != 0 {
			t.Errorf("accepted invalid stream of %d bytes", len(raw))
		}
	}
	if err := run([]string{"encode", ".", "-o", "-"}, nil, io.Discard); err == nil {
		t.Fatal("accepted directory on stdout")
	}
}

func TestPipedInputError(t *testing.T) {
	t.Chdir(t.TempDir())
	writeWAV(t, "source.wav", 1, 2, []int16{1, 3, 5})
	raw, err := os.ReadFile("source.wav")
	if err != nil {
		t.Fatal(err)
	}
	binary.LittleEndian.PutUint32(raw[4:], 0xffffffff)
	binary.LittleEndian.PutUint32(raw[40:], 0xffffffff)
	input := io.MultiReader(bytes.NewReader(raw), iotest.ErrReader(io.ErrClosedPipe))
	if err := run([]string{"encode", "-", "-o", "bad.paku"}, input, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("lost pipe error: %v", err)
	}
	if _, err := os.Stat("bad.paku"); !os.IsNotExist(err) {
		t.Fatal("left a partial output")
	}
}

func TestStereoPipe(t *testing.T) {
	t.Chdir(t.TempDir())
	pcm := make([]int16, 2048)
	for i := range pcm {
		pcm[i] = int16(i * 741)
	}
	writeWAV(t, "music.wav", 2, 2, pcm)
	wav, err := os.ReadFile("music.wav")
	if err != nil {
		t.Fatal(err)
	}
	want, err := paku.EncodeStereo(pcm, 44100)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run([]string{"encode", "-"}, bytes.NewReader(wav), &out); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), want) {
		t.Fatal("stereo pipe differs from Go API")
	}
}
