package suite

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"runtime"
	"slices"
	"time"
)

type Row struct {
	Sample, Category, Codec       string
	Frames, Rate, Channels, Bytes int
	SNR                           *float64
	WorstSNR                      *float64 `json:",omitempty"`
	SNRMS                         float64  `json:",omitempty"`
	SNRChannel                    int      `json:",omitempty"`
	StereoDelta                   *float64 `json:",omitempty"`
	Distance                      *float64 `json:",omitempty"`
	WorstDistance                 *float64 `json:",omitempty"`
	DistanceMS                    float64  `json:",omitempty"`
	DistanceChannel               int      `json:",omitempty"`
	GainDivisor                   float64  `json:",omitempty"`
	P50NS, P99NS, DecodeNS        float64
	AllocBytes, Allocs, LiveBytes int64
}
type Voices struct {
	Codec                    string
	Count, Callbacks, Misses int
	P50NS, P99NS, MaxNS      float64
}

func percentile(sorted []int64, p int) float64 {
	return float64(sorted[(len(sorted)*p+99)/100-1])
}

// Require exact duration and channel layout. Never pad short output, trim
// mismatches, or optimize correlation against the source.
func (p packet) decode(dst []int16, stride int, ticks *[]int64) error {
	if err := p.admit(); err != nil {
		return err
	}
	v, err := p.voice()
	if err != nil {
		return err
	}
	more := dst[:p.info.Channels]
	for len(dst) > 0 {
		k := min(stride, len(dst))
		var start time.Time
		if ticks != nil {
			start = time.Now()
		}
		n, err := v.Read(dst[:k])
		if ticks != nil && k == stride {
			*ticks = append(*ticks, time.Since(start).Nanoseconds())
		}
		if err != nil || n != k {
			return fmt.Errorf("wanted %d PCM values, got %d (%v)", k, n, err)
		}
		dst = dst[n:]
	}
	if n, err := v.Read(more); n != 0 || err != io.EOF {
		return errors.New("decoded past end of clip")
	}
	return nil
}

func snr(ref []byte, decoded []int16) (*float64, error) {
	if len(ref) != 2*len(decoded) {
		return nil, errors.New("PCM length mismatch")
	}
	var energy, noise float64
	for i, y := range decoded {
		x := float64(int16(binary.LittleEndian.Uint16(ref[2*i:])))
		d := x - float64(y)
		energy += x * x
		noise += d * d
	}
	if noise == 0 {
		return nil, nil
	}
	if energy == 0 {
		return nil, errors.New("SNR undefined on silent source")
	}
	db := 10 * math.Log10(energy/noise)
	return &db, nil
}

// Estimate retained Go heap after one callback. Divide a live batch by the
// number of voices, excluding input, output and pre-opened shared clip tables.
func (p packet) retained(dst []int16) (int64, error) {
	if err := p.admit(); err != nil {
		return 0, err
	}
	var batch [64]decoder
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	for i := range batch {
		v, err := p.voice()
		if err != nil {
			return 0, err
		}
		if n, err := v.Read(dst); err != nil || n != len(dst) {
			return 0, io.ErrUnexpectedEOF
		}
		batch[i] = v
	}
	runtime.GC()
	runtime.ReadMemStats(&b)
	// The output slice borrows a full-clip buffer. It must stay live on
	// both sides or its collection would dwarf the memory of small readers.
	runtime.KeepAlive(dst)
	runtime.KeepAlive(batch)
	runtime.KeepAlive(p)
	if b.HeapAlloc < a.HeapAlloc {
		return -1, nil
	}
	return (int64(b.HeapAlloc) - int64(a.HeapAlloc)) / int64(len(batch)), nil
}

func (p packet) measure(ref []byte, repeats, buffer int) (Row, error) {
	s := p.info
	row := Row{Sample: s.Sample, Category: s.Category, Codec: p.codec, Frames: s.Frames, Rate: s.Rate, Channels: s.Channels, Bytes: len(p.data)}
	stride := buffer * s.Channels
	dst := make([]int16, s.Frames*s.Channels)
	if err := p.decode(dst, stride, nil); err != nil {
		return row, err
	}
	db, err := snr(ref, dst)
	if err != nil {
		return row, err
	}
	row.SNR = db
	row.localMetrics(ref, dst)
	// Use distinct passes for wall-clock duration and per-buffer percentiles.
	totals := make([]int64, repeats)
	ticks := make([]int64, 0, len(dst)/stride*repeats)
	for i := range totals {
		start := time.Now()
		if err := p.decode(dst, stride, nil); err != nil {
			return row, err
		}
		totals[i] = time.Since(start).Nanoseconds()
		if err := p.decode(dst, stride, &ticks); err != nil {
			return row, err
		}
	}
	slices.Sort(totals)
	slices.Sort(ticks)
	row.DecodeNS = percentile(totals, 50)
	if len(ticks) == 0 {
		return row, errors.New("clip shorter than a playback buffer")
	}
	row.P50NS, row.P99NS = percentile(ticks, 50), percentile(ticks, 99)
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	if err := p.decode(dst, stride, nil); err != nil {
		return row, err
	}
	runtime.ReadMemStats(&b)
	row.AllocBytes, row.Allocs = int64(b.TotalAlloc-a.TotalAlloc), int64(b.Mallocs-a.Mallocs)
	row.LiveBytes, err = p.retained(dst[:stride])
	// A GC can also release unrelated runtime data, especially on the
	// first sample. Repeat physically impossible readings once.
	if err == nil && (row.LiveBytes <= 0 || row.LiveBytes > row.AllocBytes) {
		row.LiveBytes, err = p.retained(dst[:stride])
		if row.LiveBytes <= 0 || row.LiveBytes > row.AllocBytes {
			row.LiveBytes = -1
		}
	}
	return row, err
}

func playback(packets []packet, count, buffer, callbacks int) (Voices, error) {
	r := Voices{Codec: packets[0].codec, Count: count, Callbacks: callbacks}
	out := make([]int16, count*buffer)
	readers := make([]decoder, count)
	for i := range packets {
		if packets[i].info.Frames <= buffer*callbacks || packets[i].info.Channels != 1 {
			return r, errors.New("playback requires long enough mono sources")
		}
		if err := packets[i].admit(); err != nil {
			return r, err
		}
	}
	for i := range readers {
		p := &packets[i%len(packets)]
		v, err := p.voice()
		if err != nil {
			return r, err
		}
		// Stagger the cursors so compressed frame boundaries are distributed.
		offset := 1 + (373*i)%min(2048, p.info.Frames-callbacks*buffer)
		if n, err := v.Read(make([]int16, offset)); err != nil || n != offset {
			return r, io.ErrUnexpectedEOF
		}
		readers[i] = v
	}
	times := make([]int64, callbacks)
	runtime.GC()
	for i := range times {
		start := time.Now()
		for j, v := range readers {
			if n, err := v.Read(out[j*buffer : (j+1)*buffer]); err != nil || n != buffer {
				return r, io.ErrUnexpectedEOF
			}
		}
		times[i] = time.Since(start).Nanoseconds()
		if times[i] >= 1e6 {
			r.Misses++
		}
	}
	slices.Sort(times)
	r.P50NS, r.P99NS, r.MaxNS = percentile(times, 50), percentile(times, 99), float64(times[len(times)-1])
	return r, nil
}
