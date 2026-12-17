package suite

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

type Results struct {
	Host, Go, LAME      string
	Repeats, Buffer, MS int
	Notes               []string
	Sources             []Source
	Rows                []Row
	Voices              []Voices
	Complexity          []Complexity
}

func host() string {
	s := runtime.GOOS + "/" + runtime.GOARCH
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "model name") {
				_, model, _ := strings.Cut(line, ":")
				return s + " · " + strings.TrimSpace(model)
			}
		}
	}
	return s
}

func loadPackets(dir string, codecs []string) (Index, [][]packet, error) {
	var idx Index
	b, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		return idx, nil, err
	}
	if err := json.Unmarshal(b, &idx); err != nil {
		return idx, nil, err
	}
	if !slices.Equal(idx.Codecs, Codecs) {
		return idx, nil, errors.New("benchmark codec list changed, run ./cmd/prepare in a new directory")
	}
	if len(idx.Entries) == 0 {
		return idx, nil, errors.New("empty benchmark index")
	}
	all := make([][]packet, len(idx.Entries))
	for i, s := range idx.Entries {
		if s.Frames <= 0 || s.Frames > 1<<26 || s.Channels < 1 || s.Channels > 2 || s.Rate <= 0 || s.SHA256 != s.Hashes[PCM] {
			return idx, nil, fmt.Errorf("invalid benchmark metadata for sample %d", i)
		}
		for _, codec := range codecs {
			// Prepared files keep their original slot when measuring a subset.
			j := slices.Index(Codecs, codec)
			data, err := os.ReadFile(packetPath(dir, i, j))
			if err != nil {
				return idx, nil, err
			}
			if digest(data) != s.Hashes[codec] || codec == PCM && len(data) != 2*s.Frames*s.Channels {
				return idx, nil, fmt.Errorf("invalid %s packet for %s", codec, s.Sample)
			}
			all[i] = append(all[i], packet{info: s.Source, codec: codec, data: data})
		}
	}
	return idx, all, nil
}

// Run all decoders serially, rotating their order between clips. Neither
// disk access nor concurrent offline encoding is in a timed interval.
func Run(dir string, repeats, buffer, voices, callbacks int, zimtohrli string) (Results, error) {
	var r Results
	if repeats < 1 || repeats > 100 || buffer < 1 || buffer > 4096 || voices < 0 || voices > 1024 || callbacks < 1 || callbacks > 100000 {
		return r, errors.New("invalid benchmark settings")
	}
	idx, all, err := loadPackets(dir, Codecs)
	if err != nil {
		return r, err
	}
	r.Host, r.Go, r.LAME = host(), runtime.Version(), idx.LAME
	r.Repeats, r.Buffer, r.MS = repeats, buffer, idx.MS
	r.Complexity, err = complexities()
	if err != nil {
		return r, err
	}
	r.Notes = []string{
		"PCM16 is raw little-endian audio. Sizes include complete streams, headers, padding and Paku stereo framing. WAV containers, external length metadata and the benchmark index are excluded.",
		"Paku uses 48-frame blocks, 960-frame restarts and noise shaping. Its budget is 70% of QOA size when the minimum packet fits. The encoder chooses independent or mid/side stereo. SEA uses 3-bit CBR.",
		idx.LAME + " encodes MP3 at 64 kbps mono or 128 kbps joint stereo. go-mp3 v0.3.4 trims 1,105 leading frames in the adapter and stops at the source length.",
		"Single-thread Go decoding from memory. Startup is included in full-clip time. Each buffer percentile uses complete reads only. Times include adapter costs and timer noise. Mixing, device I/O and resampling are excluded.",
		"Heap per voice estimates retained Go heap after one buffer across 64 simultaneous readers. Excludes shared clip tables, encoded data and caller output. Total allocated bytes include opening a fresh clip. Neither metric measures peak process memory.",
		"SNR compares aligned PCM16 across both channels. It measures waveform error. Listening quality, especially for MP3 and noise shaping, needs separate evaluation.",
		"Worst SNR scans individual channels every 10 ms including the last 20 ms. Source RMS must reach −60 dBFS. Stereo shift is the change in side/mid energy ratio, clipped to ±40 dB before subtraction.",
		"Decoder decisions exclude benchmark adapters. QOA and SEA use in-memory readers. Paku includes seeking and both stereo builds. MP3 includes the full pinned decoder.",
	}
	if idx.MS > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("Each clip uses the highest-energy %d ms window, or the full input when shorter. No normalization.", idx.MS))
	}
	old := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(old)
	var overhead [2048]int64
	for i := range overhead {
		start := time.Now()
		overhead[i] = time.Since(start).Nanoseconds()
	}
	slices.Sort(overhead[:])
	r.Notes = append(r.Notes, fmt.Sprintf("Empty timer interval median %.0f ns, p99 %.0f ns. Per-buffer timings include this overhead. Use the playback table or whole-clip totals for very fast readers.", percentile(overhead[:], 50), percentile(overhead[:], 99)))
	for i, set := range all {
		r.Sources = append(r.Sources, set[0].info)
		rows := make([]Row, len(set))
		for j := range set {
			k := (j + i) % len(set)
			p := &set[k]
			rows[k], err = p.measure(set[0].data, repeats, buffer)
			if err != nil {
				return r, fmt.Errorf("%s %s: %w", p.info.Sample, p.codec, err)
			}
		}
		r.Rows = append(r.Rows, rows...)
		if (i+1)%10 == 0 {
			fmt.Fprintf(os.Stderr, "Measured %d of %d clips\n", i+1, len(all))
		}
	}
	if voices > 0 {
		if err := r.playback(all, voices, buffer, callbacks); err != nil {
			return r, err
		}
	}
	if zimtohrli != "" {
		if err := r.perceptual(all, zimtohrli); err != nil {
			return r, err
		}
	}
	return r, nil
}

func (r *Results) playback(all [][]packet, voices, buffer, callbacks int) error {
	// Use a single native rate for every participant in this workload.
	hz, n := 0, 0
	for _, rate := range []int{48000, 44100, 32000} {
		eligible := 0
		for _, s := range r.Sources {
			if s.Channels == 1 && s.Rate == rate && s.Frames >= buffer*callbacks+2048 {
				eligible++
			}
		}
		if eligible > n {
			hz, n = rate, eligible
		}
	}
	if n == 0 {
		return errors.New("no long enough mono source for voice workload (reduce -callbacks or use -voices 0)")
	}
	r.Notes = append(r.Notes, fmt.Sprintf("Playback uses %d distinct %d Hz mono clips cyclically assigned to %d voices. Starts are staggered by up to 2,048 frames. Cursors are opened before timing. GC remains enabled.", n, hz, voices))
	for k, codec := range Codecs {
		var eligible []packet
		for _, set := range all {
			s := set[k].info
			if s.Channels == 1 && s.Rate == hz && s.Frames >= buffer*callbacks+2048 {
				eligible = append(eligible, set[k])
			}
		}
		v, err := playback(eligible, voices, buffer, callbacks)
		if err != nil {
			return fmt.Errorf("%s playback: %w", codec, err)
		}
		r.Voices = append(r.Voices, v)
		fmt.Fprintf(os.Stderr, "%s %d voices p99 %.3f ms, %d/%d misses\n", codec, voices, v.P99NS/1e6, v.Misses, callbacks)
	}
	return nil
}
