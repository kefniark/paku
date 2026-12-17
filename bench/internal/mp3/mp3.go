// Package mp3 benchmarks LAME CBR encoding and incremental go-mp3 playback.
// It accepts only streams produced by Encode, with the original frame count
// supplied by the benchmark. It is not a general MP3 file reader.
package mp3

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"

	gomp3 "github.com/hajimehoshi/go-mp3"
)

// LAME's encoder.h defines the combined codec delay as ENCDELAY + 528 + 1.
// The go-mp3 decoder exposes the full synthesis output, including this delay.
// Encode disables the Info frame so there is no extra 1152-sample offset.
const delay = 576 + 529

var errFormat = errors.New("mp3 benchmark: expected untagged MPEG-1 Layer III CBR, 32/44.1/48 kHz, mono or stereo")

func valid(rate, channels int) bool {
	return (rate == 32000 || rate == 44100 || rate == 48000) && (channels == 1 || channels == 2)
}

// Encode runs LAME offline with one 64 kbps budget per source channel.
// Force the original sample rate, even when LAME would otherwise resample.
func Encode(pcm []int16, rate, channels int) ([]byte, error) {
	if !valid(rate, channels) || len(pcm) == 0 || len(pcm)%channels != 0 {
		return nil, errFormat
	}
	mode := "j"
	if channels == 1 {
		mode = "m"
	}
	khz := strconv.FormatFloat(float64(rate)/1000, 'f', -1, 64)
	cmd := exec.Command("lame", "--silent", "-r", "--bitwidth", "16", "--signed", "--little-endian",
		"-s", khz, "--resample", khz, "-m", mode, "--cbr", "-b", strconv.Itoa(64*channels), "-t", "-", "-")
	raw := make([]byte, 2*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(raw[2*i:], uint16(v))
	}
	cmd.Stdin = bytes.NewReader(raw)
	data, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("lame: %w: %s", err, bytes.TrimSpace(exit.Stderr))
		}
		return nil, err
	}
	if !profile(data, channels) {
		return nil, errFormat
	}
	return data, nil
}

// Check the first frame's version, layer, absence of CRC, bitrate and
// channel mode. The side information occupies 17 mono or 32 stereo bytes.
func profile(data []byte, channels int) bool {
	bitrateIndex, side := 5, 17
	if channels == 2 {
		bitrateIndex, side = 9, 32
	}
	if len(data) < 8+side || data[0] != 0xff || data[1] != 0xfb || int(data[2]>>4) != bitrateIndex ||
		(data[3]>>6 == 3) != (channels == 1) {
		return false
	}
	tag := string(data[4+side : 8+side])
	return tag != "Info" && tag != "Xing"
}

// Decoder keeps a single sequential decoder and one 128-frame conversion buffer.
type Decoder struct {
	stream              *gomp3.Decoder
	channels, remaining int
	scratch             [128 * 4]byte
}

// NewDecoder primes go-mp3 and drops the fixed codec delay. The caller owns
// data and must keep it immutable throughout playback.
func NewDecoder(data []byte, rate, channels, frames int) (*Decoder, error) {
	if !valid(rate, channels) || frames <= 0 || !profile(data, channels) {
		return nil, errFormat
	}
	// go-mp3 builds a whole-file seek index for io.Seeker inputs. A non-seekable
	// reader reflects the sequential playback workload and avoids that index.
	stream, err := gomp3.NewDecoder(bytes.NewBuffer(data))
	if err != nil {
		return nil, err
	}
	if stream.SampleRate() != rate {
		return nil, errFormat
	}
	d := &Decoder{stream: stream, channels: channels, remaining: frames}
	for n := delay * 4; n > 0; {
		skip := min(n, len(d.scratch))
		if _, err := io.ReadFull(stream, d.scratch[:skip]); err != nil {
			return nil, err
		}
		n -= skip
	}
	return d, nil
}

// Read returns interleaved int16 values. Stop at the source length to trim
// trailing frame padding, then return io.EOF on the next call.
func (d *Decoder) Read(dst []int16) (int, error) {
	if d.remaining == 0 {
		return 0, io.EOF
	}
	if len(dst)%d.channels != 0 {
		return 0, io.ErrShortBuffer
	}
	done := 0
	for len(dst) > 0 && d.remaining > 0 {
		count := min(len(dst)/d.channels, d.remaining, len(d.scratch)/4)
		if _, err := io.ReadFull(d.stream, d.scratch[:4*count]); err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return done, err
		}
		// go-mp3 returns little-endian stereo, duplicating mono samples.
		for i := 0; i < count; i++ {
			dst[i*d.channels] = int16(binary.LittleEndian.Uint16(d.scratch[4*i:]))
			if d.channels == 2 {
				dst[2*i+1] = int16(binary.LittleEndian.Uint16(d.scratch[4*i+2:]))
			}
		}
		d.remaining -= count
		n := count * d.channels
		done += n
		dst = dst[n:]
	}
	return done, nil
}
