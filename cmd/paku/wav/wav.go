// Package wav reads mono and stereo integer PCM WAV files for offline encoding.
package wav

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// Format describes the input. Samples counts frames per channel.
type Format struct {
	Channels int
	Rate     int
	Samples  uint32
}

var le = binary.LittleEndian
var errTooLong = errors.New("WAV exceeds the PCM frame limit, split the clip before encoding")
var errEmpty = errors.New("WAV contains no audio samples")

// WAVE_FORMAT_EXTENSIBLE carries the encoding in a GUID. Its valid
// bits are left-aligned, so the same PCM16 conversion works for both headers.
func integerPCM(p []byte) bool {
	if len(p) < 16 {
		return false
	}
	switch le.Uint16(p) {
	case 1:
		return true
	case 0xfffe:
		const pcm = "\x01\x00\x00\x00\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"
		return len(p) >= 40 && le.Uint16(p[16:]) == 22 &&
			le.Uint16(p[18:]) <= le.Uint16(p[14:]) && string(p[24:40]) == pcm
	}
	return false
}

func parseFormat(p []byte) (Format, int, error) {
	if len(p) < 16 {
		return Format{}, 0, errors.New("WAV format chunk is too short")
	}
	if !integerPCM(p) {
		return Format{}, 0, errors.New("expected integer PCM audio, convert with FFmpeg using -c:a pcm_s16le -f wav")
	}
	f := Format{Channels: int(le.Uint16(p[2:])), Rate: int(le.Uint32(p[4:]))}
	bits := int(le.Uint16(p[14:]))
	switch {
	case f.Channels < 1 || f.Channels > 2:
		return f, 0, fmt.Errorf("WAV has %d channels, expected mono or stereo", f.Channels)
	case f.Rate < 1 || f.Rate > 0xffffff:
		return f, 0, fmt.Errorf("invalid WAV sample rate of %d Hz", f.Rate)
	case bits != 16 && bits != 24 && bits != 32:
		return f, 0, fmt.Errorf("unsupported %d-bit WAV, use 16-, 24- or 32-bit integer PCM", bits)
	case int(le.Uint16(p[12:])) != bits/8*f.Channels:
		return f, 0, errors.New("WAV frame size does not match the channel count and bit depth")
	}
	return f, bits / 8, nil
}

// Parse reads a complete WAV held in memory.
func Parse(b []byte) (Format, []int16, error) {
	return Read(bytes.NewReader(b), int64(len(b)))
}

// Read converts integer PCM to interleaved PCM16. Pass the file size in
// bytes, or -1 for a pipe where FFmpeg may mark lengths as unknown.
func Read(r io.Reader, size int64) (Format, []int16, error) {
	var f Format
	var h [40]byte
	if _, err := io.ReadFull(r, h[:12]); err != nil {
		if err == io.EOF {
			return f, nil, errors.New("empty input, expected a WAV header")
		}
		if err == io.ErrUnexpectedEOF {
			return f, nil, errors.New("truncated WAV header")
		}
		return f, nil, fmt.Errorf("reading WAV header: %w", err)
	}
	if string(h[:4]) != "RIFF" || string(h[8:12]) != "WAVE" {
		return f, nil, errors.New("expected a RIFF WAV header, use FFmpeg with -f wav -c:a pcm_s16le")
	}
	length := le.Uint32(h[4:])
	stream := size < 0 && length == math.MaxUint32
	if length < 4 {
		return f, nil, errors.New("invalid RIFF length")
	}
	if size >= 0 && int64(length)+8 > size {
		return f, nil, fmt.Errorf("truncated WAV, header declares %d bytes but file has %d", int64(length)+8, size)
	}
	var chunks *io.LimitedReader
	if !stream {
		chunks = &io.LimitedReader{R: r, N: int64(length) - 4}
		r = chunks
	}
	width := 0
	for {
		if _, err := io.ReadFull(r, h[:8]); err != nil {
			if err == io.EOF {
				return f, nil, errors.New("missing WAV data chunk")
			}
			return f, nil, fmt.Errorf("reading WAV chunk: %w", err)
		}
		n := int64(le.Uint32(h[4:]))
		if chunks != nil && n > chunks.N {
			return f, nil, fmt.Errorf("WAV chunk %q exceeds the RIFF length", h[:4])
		}
		skip := n + n%2
		switch string(h[:4]) {
		case "fmt ":
			if width != 0 {
				return f, nil, errors.New("duplicate WAV format chunk")
			}
			p := h[:min(n, int64(len(h)))]
			if _, err := io.ReadFull(r, p); err != nil {
				return f, nil, fmt.Errorf("reading WAV format: %w", err)
			}
			var err error
			f, width, err = parseFormat(p)
			if err != nil {
				return f, nil, err
			}
			skip -= int64(len(p))
		case "data":
			if width == 0 {
				return f, nil, errors.New("missing WAV format before audio data")
			}
			if n == 0 {
				return f, nil, errEmpty
			}
			if stream && n == math.MaxUint32 {
				n = -1
			}
			pcm, err := readPCM(r, n, width, f.Channels, size >= 0)
			if err != nil {
				return f, nil, fmt.Errorf("reading WAV samples: %w", err)
			}
			if chunks != nil && size < 0 {
				// A pipe with a normal RIFF header still promises all declared bytes.
				if _, err := io.CopyN(io.Discard, r, chunks.N); err != nil {
					return f, nil, fmt.Errorf("reading WAV trailer: %w", err)
				}
			}
			f.Samples = uint32(len(pcm) / f.Channels)
			return f, pcm, nil
		}
		if _, err := io.CopyN(io.Discard, r, skip); err != nil {
			return f, nil, fmt.Errorf("skipping WAV metadata: %w", err)
		}
	}
}

// Convert complete frames in batches so the offline encoder retains only
// PCM16, even for a 32-bit source. Never preallocate from a pipe header.
func readPCM(r io.Reader, n int64, width, channels int, knownSize bool) ([]int16, error) {
	// Paku supports up to 2^30 frames. A PCM16 slice must also fit in memory
	// addressable by an int on this platform.
	maxValues := min(int64(channels)<<30, math.MaxInt/2)
	if n > maxValues*int64(width) {
		return nil, errTooLong
	}
	var pcm []int16
	var data *io.LimitedReader
	if n >= 0 {
		data = &io.LimitedReader{R: r, N: n}
		r = data
		if knownSize {
			pcm = make([]int16, 0, n/int64(width))
		}
	}
	var buf [24 * 1024]byte // divisible by all supported frame sizes
	for {
		k, err := io.ReadFull(r, buf[:])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return nil, err
		}
		// Some 24-bit writers count the final zero alignment byte.
		if width == 3 && k%2 == 0 && k%(width*channels) == 1 && buf[k-1] == 0 {
			k--
		}
		if k%(width*channels) != 0 {
			return nil, errors.New("incomplete final PCM frame")
		}
		if int64(len(pcm))+int64(k/width) > maxValues {
			return nil, errTooLong
		}
		for i := width; i <= k; i += width {
			pcm = append(pcm, int16(le.Uint16(buf[i-2:i])))
		}
		if err != nil {
			break
		}
	}
	if data != nil && data.N != 0 {
		return nil, io.ErrUnexpectedEOF
	}
	if len(pcm) == 0 {
		return nil, errEmpty
	}
	return pcm, nil
}
