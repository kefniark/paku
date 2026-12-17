// Package paku encodes PCM16 offline and decodes immutable Paku clips.
// Open clips before playback. At and Read use caller-owned voices and
// output buffers without allocating on the Go heap.
package paku

import (
	"encoding/binary"
	"errors"
)

const (
	signature  = "PAKU\x00\x00\x00\x00"
	block      = 48
	unitBytes  = block / 8 // One more residual bit per sample.
	group      = 20 * block
	gainOffset = 48
	headerSize = gainOffset + 31*2
	maxSamples = 1 << 30
	maxRate    = 0xffffff
)

var le = binary.LittleEndian
var errInvalid = errors.New("paku: invalid clip or parameters")

func inRange(x, low, high int) bool { return low <= x && x <= high }

type bank [8][2]int32

// The tag's high three bits select a predictor and its low five bits
// jointly encode gain and width. Row zero means exact prediction.
var widths = [32]byte{
	1, 1, 1, 1, 1, 1, 1, 1, 1,
	2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2,
	3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3,
}

func widthFor(tag byte) int { return int(widths[tag&31]) }

func signedPair(data []byte) (int32, int32) {
	return int32(int16(le.Uint16(data))), int32(int16(le.Uint16(data[2:])))
}

func levels(gain int32) (row [8]int32) {
	for j, q := range [...]int32{3, 11, 19, 28} {
		x := (gain*q + 2) / 4
		row[2*j], row[2*j+1] = x, -x
	}
	return row
}

// Clip holds a validated mono packet, its decoding tables and a seek index.
// Any number of voices can share a clip.
type Clip struct {
	data          []byte
	rate, samples int
	bank          bank
	values        [32][8]int32
	offsets       []uint32
}

// Samples returns the number of mono samples.
func (c *Clip) Samples() int { return c.samples }

// Rate returns the sample rate in Hz.
func (c *Clip) Rate() int { return c.rate }

// Open validates a mono Paku packet and builds its seek index.
// Keep data immutable while the clip or any of its voices are in use.
func Open(data []byte) (*Clip, error) {
	if len(data) < headerSize || string(data[:8]) != signature {
		return nil, errInvalid
	}
	rate, n := int(le.Uint32(data[8:])), int(le.Uint32(data[12:]))
	if !inRange(rate, 1, maxRate) || !inRange(n, 1, maxSamples) ||
		len(data) < headerSize+(1+unitBytes)*((n+block-1)/block) {
		return nil, errInvalid
	}
	c := &Clip{data: data, rate: rate, samples: n}
	for i := range c.bank {
		c.bank[i][0], c.bank[i][1] = signedPair(data[16+4*i:])
	}
	for i := 1; i < len(c.values); i++ {
		gain := le.Uint16(data[gainOffset+2*(i-1):])
		if !inRange(int(gain), 1, 16384) {
			return nil, errInvalid
		}
		c.values[i] = levels(int32(gain))
	}
	c.offsets = make([]uint32, (n+group-1)/group)
	off := headerSize
	for g := range c.offsets {
		c.offsets[g] = uint32(off)
		off += 4
		for i := 0; i < min(group, n-g*group); i += block {
			if off >= len(data) {
				return nil, errInvalid
			}
			off += 1 + unitBytes*widthFor(data[off])
		}
	}
	if off != len(data) {
		return nil, errInvalid
	}
	return c, nil
}

type filter struct{ older, newer int32 }

func (f filter) predict(p [2]int32) int32 { return (f.newer*p[0] + f.older*p[1]) >> 13 }
func (f filter) next(x int32) filter      { return filter{f.newer, x} }
func clip16(x int32) int32                { return min(32767, max(-32768, x)) }

// Voice is a copyable mono cursor. Each voice must have a single owner.
type Voice struct {
	clip     *Clip
	pos, off uint32 // Both fit even at maxSamples with three-bit codes.
	f        filter
}

// At accepts positions from zero through Samples without allocating on
// the heap. It jumps to the nearest preceding restart and reconstructs
// at most 959 samples to reach the requested position.
func (c *Clip) At(sample int) (Voice, error) {
	if uint(sample) > uint(c.samples) {
		return Voice{}, errInvalid
	}
	if sample == c.samples {
		return Voice{clip: c, pos: uint32(sample)}, nil
	}
	g := sample / group
	v := Voice{clip: c, pos: uint32(g * group), off: c.offsets[g]}
	if skip := sample % group; skip != 0 {
		var discard [group]int16
		v.Read(discard[:skip])
	}
	return v, nil
}

// Read writes mono samples into dst and returns the count, zero at end.
// It does not retain dst or allocate on the heap.
func (v *Voice) Read(dst []int16) int {
	c, f := v.clip, v.f
	n := min(len(dst), c.samples-int(v.pos))
	data := c.data[v.off:]
	for done := 0; done < n; {
		if v.pos%group == 0 {
			f.older, f.newer = signedPair(data)
			data = data[4:]
		}
		tag := data[0]
		pair, row := c.bank[tag>>5], &c.values[tag&31]
		width := uint(widthFor(tag))
		start := int(v.pos % block)
		out := dst[done:min(n, done+block-start)]

		// Read the byte containing the code's last bit and the byte
		// before it (initially the tag). This never reads past the block.
		last := uint(start+1)*width - 1
		for i := range out {
			j := last / 8
			word := le.Uint16(data[j : j+2])
			// Align the last bit with bit 15, then take the top width bits.
			code := word << (7 - last%8) >> (16 - width)
			x := clip16(f.predict(pair) + row[code])
			f = f.next(x)
			out[i] = int16(x)
			last += width
		}
		done += len(out)
		v.pos += uint32(len(out))
		if start+len(out) == block {
			data = data[1+unitBytes*width:]
		}
	}
	v.f, v.off = f, uint32(len(c.data)-len(data))
	return n
}
