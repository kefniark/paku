package wav

import (
	"bytes"
	"strings"
	"testing"
)

func TestExtensiblePCM(t *testing.T) {
	var fmt [40]byte
	le.PutUint16(fmt[:], 0xfffe)
	le.PutUint16(fmt[14:], 32)
	le.PutUint16(fmt[16:], 22)
	le.PutUint16(fmt[18:], 24)
	copy(fmt[24:], []byte{1, 0, 0, 0, 0, 0, 16, 0, 128, 0, 0, 170, 0, 56, 155, 113})
	if !integerPCM(fmt[:]) {
		t.Fatal("rejected 24 valid bits in a 32-bit container")
	}
	for i := range len(fmt) {
		if integerPCM(fmt[:i]) {
			t.Fatalf("accepted a %d-byte extended header", i)
		}
	}
	for off, value := range map[int]byte{16: 0, 18: 33, 24: 3, 39: 0} {
		bad := fmt
		bad[off] = value
		if integerPCM(bad[:]) {
			t.Errorf("accepted invalid field at %d", off)
		}
	}
}

func TestWAVDiagnostics(t *testing.T) {
	var wav [48]byte
	copy(wav[:], "RIFF")
	le.PutUint32(wav[4:], 40)
	copy(wav[8:], "WAVEfmt ")
	le.PutUint32(wav[16:], 16)
	le.PutUint16(wav[20:], 1)
	le.PutUint16(wav[22:], 1)
	le.PutUint32(wav[24:], 48000)
	le.PutUint16(wav[32:], 2)
	le.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	le.PutUint32(wav[40:], 4)
	if _, _, err := Parse(wav[:]); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		off   int
		value byte
		want  string
	}{
		{0, 0, "RIFF WAV"},
		{4, 44, "truncated WAV"},
		{20, 3, "pcm_s16le"},
		{22, 6, "6 channels"},
		{32, 4, "frame size"},
		{34, 8, "8-bit"},
		{40, 0, "no audio samples"},
		{40, 3, "incomplete final PCM frame"},
		{40, 10, "exceeds the RIFF length"},
	} {
		bad := wav
		bad[tc.off] = tc.value
		if _, _, err := Parse(bad[:]); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("expected %q, got %v", tc.want, err)
		}
	}
}

func FuzzWAV(f *testing.F) {
	f.Add([]byte("RIFF\xff\xff\xff\xffWAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\xbb\x00\x00\x00\x77\x01\x00\x02\x00\x10\x00data\xff\xff\xff\xff\x00\x00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, size := range []int64{int64(len(b)), -1} {
			format, pcm, err := Read(bytes.NewReader(b), size)
			if err == nil && (len(pcm) == 0 || len(pcm) != format.Channels*int(format.Samples) || format.Channels < 1 || format.Channels > 2 || format.Rate <= 0) {
				t.Fatalf("invalid decoded layout %+v for %d values", format, len(pcm))
			}
		}
	})
}
