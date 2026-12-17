package paku

import "errors"

// StereoClip owns two immutable Paku channels at one rate and duration.
type StereoClip struct {
	left, right *Clip
	midSide     bool
}

// OpenStereo borrows an immutable packet produced by EncodeStereo.
// It allocates both channel clips and their indexes once, before playback.
// The low 31 prefix bits give the first stream's length. Bit 31 signals mid/side.
func OpenStereo(data []byte) (*StereoClip, error) {
	if len(data) < 4 {
		return nil, errors.New("paku: missing stereo prefix")
	}
	word := le.Uint32(data)
	data = data[4:]
	n := int(word & 0x7fffffff)
	if n > len(data) {
		return nil, errors.New("paku: invalid channel length")
	}
	a, err := Open(data[:n])
	if err != nil {
		return nil, err
	}
	b, err := Open(data[n:])
	if err != nil {
		return nil, err
	}
	if a.samples != b.samples || a.rate != b.rate {
		return nil, errors.New("paku: mismatched stereo channels")
	}
	return &StereoClip{a, b, word>>31 != 0}, nil
}

// Samples returns the number of stereo frames.
func (c *StereoClip) Samples() int { return c.left.samples }

// Rate returns the sample rate in Hz.
func (c *StereoClip) Rate() int { return c.left.rate }

// StereoVoice is a copyable stereo playback cursor.
type StereoVoice struct {
	left, right Voice
	midSide     bool
}

// At starts both channels at the given frame, including the end position.
// The returned cursor is a value. Seeking performs no heap allocations.
func (c *StereoClip) At(frame int) (StereoVoice, error) {
	a, err := c.left.At(frame)
	if err != nil {
		return StereoVoice{}, err
	}
	// OpenStereo already checked that the two channels have equal lengths.
	b, _ := c.right.At(frame)
	return StereoVoice{a, b, c.midSide}, nil
}

// Read writes interleaved left/right PCM and returns the number of int16
// values written. An unpaired final slot is left untouched. Read uses
// fixed stack scratch space and never retains dst.
func (v *StereoVoice) Read(dst []int16) int {
	var a, b [128]int16
	frames := min(len(dst)/2, v.left.clip.samples-int(v.left.pos))
	for base := 0; base < frames; base += len(a) {
		n := min(len(a), frames-base)
		v.left.Read(a[:n])
		v.right.Read(b[:n])
		out := dst[2*base : 2*(base+n)]
		// Direct stereo and converted vectors only need interleaving.
		direct := n
		if v.midSide {
			direct = midSideVectors(a[:n], b[:n])
			for i := direct; i < n; i++ {
				m, s := int32(a[i]), int32(b[i])
				out[2*i], out[2*i+1] = int16(clip16(m+s)), int16(clip16(m-s))
			}
		}
		for i := range direct {
			out[2*i], out[2*i+1] = a[i], b[i]
		}
	}
	return 2 * frames
}
