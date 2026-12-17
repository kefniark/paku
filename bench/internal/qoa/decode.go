// Package qoa implements the mono and stereo QOA benchmark codec.
package qoa

import (
	"encoding/binary"
	"errors"
	"io"

	"github.com/kefniark/paku/bench/internal/lms"
)

const (
	span       = 20
	sliceBytes = 8
	chunk      = 256 * span
)

var be = binary.BigEndian
var errFormat = errors.New("QOA: invalid or unsupported benchmark stream")
var scales = [16]int32{1, 7, 21, 45, 84, 138, 211, 304, 421, 562, 731, 928, 1157, 1419, 1715, 2048}
var residuals = lms.Table(scales)

func chunkBytes(n, channels int) int {
	return 8 + channels*(16+sliceBytes*((n+span-1)/span))
}

type Decoder struct {
	data                             []byte
	filter                           [2]lms.State
	channels, remaining, pos, frames int
}

// NewDecoder checks every frame header and the final slice's unused bits
// before any playback. No per-frame index or buffered samples are required.
func NewDecoder(data []byte, wantRate, wantChannels, wantFrames int) (*Decoder, error) {
	if len(data) < 16 || string(data[:4]) != "qoaf" {
		return nil, errFormat
	}
	n := int(be.Uint32(data[4:]))
	channels, rate := int(data[8]), be.Uint32(data[8:])&0xffffff
	if n <= 0 || channels < 1 || channels > 2 || rate == 0 {
		return nil, errFormat
	}
	if int(rate) != wantRate || channels != wantChannels || n != wantFrames {
		return nil, errFormat
	}
	p := data[8:]
	for left := n; left > 0; left -= chunk {
		frames := min(left, chunk)
		size := chunkBytes(frames, channels)
		if len(p) < size || be.Uint32(p) != be.Uint32(data[8:]) ||
			int(be.Uint16(p[4:])) != frames || int(be.Uint16(p[6:])) != size {
			return nil, errFormat
		}
		p = p[size:]
	}
	if len(p) != 0 {
		return nil, errFormat
	}
	if tail := n % span; tail != 0 {
		mask := uint64(1)<<(3*(span-tail)) - 1
		for c := 1; c <= channels; c++ {
			if be.Uint64(data[len(data)-c*sliceBytes:])&mask != 0 {
				return nil, errFormat
			}
		}
	}
	return &Decoder{data: data[8:], channels: channels, remaining: n}, nil
}

func (d *Decoder) restart() {
	if d.frames > 0 {
		d.data = d.data[chunkBytes(d.frames, d.channels):]
	}
	d.pos = 0
	d.frames = min(chunk, d.remaining)
	for c := 0; c < d.channels; c++ {
		p := d.data[8+16*c:]
		for i := range d.filter[c].Weights {
			d.filter[c].History[i] = int32(int16(be.Uint16(p[2*i:])))
			d.filter[c].Weights[i] = int32(int16(be.Uint16(p[8+2*i:])))
		}
	}
}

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
	slices := d.data[8+16*d.channels:]
	for c := 0; c < d.channels; c++ {
		s := &d.filter[c]
		j := d.pos/span*d.channels + c
		word := be.Uint64(slices[j*sliceBytes:])
		row := &residuals[word>>60]
		word <<= 4 + 3*(d.pos%span)
		for i := c; i < len(dst); i += d.channels {
			r := row[word>>61]
			x := lms.Clamp(s.Predict() + r)
			dst[i] = int16(x)
			s.Update(x, r)
			word <<= 3
		}
	}
}
