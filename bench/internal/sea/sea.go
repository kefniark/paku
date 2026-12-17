// Package sea implements the SEA v1 default CBR profile in Go for benchmarks.
// Based on Dani Biró's MIT-licensed SEA codec (see LICENSE):
// https://github.com/Daninet/sea-codec/tree/a6f36621649b4afdfed9b661a80e43bec29ca5e7
package sea

import (
	"encoding/binary"
	"errors"
	"io"

	"github.com/kefniark/paku/bench/internal/lms"
)

const (
	header   = 22
	chunk    = 5120               // frames per restart
	span     = 20                 // frames per scale factor
	chunkTag = "\x01\x43\x14\x5a" // CBR, four scale bits, three residual bits
)

var le = binary.LittleEndian
var errFormat = errors.New("SEA: invalid or unsupported default CBR stream")

// Truncated powers of (index+1)^(11.20/4) for the three-bit profile.
// Both signed values are rounded away from zero on a half step.
var gains = [16]int32{1, 6, 21, 48, 90, 150, 232, 337, 469, 630, 823, 1051, 1315, 1618, 1963, 2352}
var residuals = lms.Table(gains)

func scaleBytes(n, channels int) int {
	return ((n+span-1)/span*channels + 1) / 2
}

func chunkBytes(n, channels int) int {
	if n == 0 {
		return 0
	}
	return 4 + 16*channels + scaleBytes(n, channels) + (n*channels*3+7)/8
}

func fileBytes(n, channels int) int {
	return header + n/chunk*chunkBytes(chunk, channels) + chunkBytes(n%chunk, channels)
}

// Decoder borrows the encoded bytes. Scales and residuals stay packed
// until playback. There is no chunk-sized scratch or decoded PCM queue.
type Decoder struct {
	data                                    []byte
	filter                                  [2]lms.State
	channels, remaining, pos, frames, codes int
}

// NewDecoder accepts complete mono or stereo v1 streams without metadata
// using the upstream default profile and a known frame count.
func NewDecoder(data []byte, wantRate, wantChannels, wantFrames int) (*Decoder, error) {
	if len(data) < header || string(data[:5]) != "seac\x01" || le.Uint16(data[8:]) != chunk || le.Uint32(data[10:]) == 0 || le.Uint32(data[18:]) != 0 {
		return nil, errFormat
	}
	channels, n := int(data[5]), int(le.Uint32(data[14:]))
	if channels < 1 || channels > 2 || n <= 0 || len(data) != fileBytes(n, channels) || int(le.Uint16(data[6:])) != chunkBytes(min(n, chunk), channels) {
		return nil, errFormat
	}
	if int(le.Uint32(data[10:])) != wantRate || channels != wantChannels || n != wantFrames {
		return nil, errFormat
	}
	data = data[header:]
	for p := data; len(p) > 0; p = p[min(len(p), chunkBytes(chunk, channels)):] {
		if string(p[:4]) != chunkTag {
			return nil, errFormat
		}
	}
	return &Decoder{data: data, channels: channels, remaining: n}, nil
}

func (d *Decoder) restart() {
	if d.frames > 0 {
		d.data = d.data[chunkBytes(d.frames, d.channels):]
	}
	d.pos = 0
	d.frames = min(chunk, d.remaining)
	d.codes = 4 + 16*d.channels + scaleBytes(d.frames, d.channels)
	for c := 0; c < d.channels; c++ {
		p := d.data[4+16*c:]
		for i := range d.filter[c].Weights {
			d.filter[c].History[i] = int32(int16(le.Uint16(p[2*i:])))
			d.filter[c].Weights[i] = int32(int16(le.Uint16(p[8+2*i:])))
		}
	}
}

// Read fills whole interleaved frames, returning the number of int16
// samples. After the last successful read, the next read returns io.EOF.
func (d *Decoder) Read(dst []int16) (int, error) {
	if d.remaining == 0 {
		return 0, io.EOF
	}
	if len(dst)%d.channels != 0 {
		return 0, io.ErrShortBuffer
	}
	n := min(d.remaining, len(dst)/d.channels) * d.channels
	for done := 0; done < n; {
		if d.pos == d.frames {
			d.restart()
		}
		count := min(d.frames-d.pos, span-d.pos%span, (n-done)/d.channels)
		d.decode(dst[done : done+count*d.channels])
		d.pos += count
		d.remaining -= count
		done += count * d.channels
	}
	return n, nil
}

func (d *Decoder) decode(dst []int16) {
	scales := d.data[4+16*d.channels:]
	codes := d.data[d.codes:]
	for c := 0; c < d.channels; c++ {
		s := &d.filter[c]
		j := d.pos/span*d.channels + c
		scale := (scales[j/2] >> (4 - 4*(j&1))) & 15
		row := &residuals[scale]
		bit := (d.pos*d.channels + c) * 3
		for i := c; i < len(dst); i += d.channels {
			// SEA stores the first bit in the most significant position.
			pair := uint16(codes[bit/8]) << 8
			if bit&7 > 5 {
				pair |= uint16(codes[bit/8+1])
			}
			r := row[pair>>(13-(bit&7))&7]
			x := lms.Clamp(s.Predict() + r)
			dst[i] = int16(x)
			s.Update(x, r)
			bit += 3 * d.channels
		}
	}
}
