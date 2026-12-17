package suite

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kefniark/paku/cmd/paku/wav"
)

type Source struct {
	Sample, Category, Path, SHA256 string
	Start, Frames, Rate, Channels  int
}

type sample struct {
	Source
	pcm []int16
}

func load(input, manifest string, ms int) ([]sample, error) {
	files := os.DirFS(input)
	if strings.EqualFold(filepath.Ext(input), ".zip") {
		z, err := zip.OpenReader(input)
		if err != nil {
			return nil, err
		}
		defer func() { _ = z.Close() }()
		files = &z.Reader
	}
	var records [][]string
	if manifest != "" {
		f, err := os.Open(manifest)
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		r := csv.NewReader(f)
		r.FieldsPerRecord = 2
		r.Comment = '#'
		records, err = r.ReadAll()
		if err != nil {
			return nil, err
		}
	} else {
		err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type().IsRegular() && strings.EqualFold(path.Ext(name), ".wav") {
				category := path.Base(path.Dir(name))
				if category == "." {
					category = "Custom"
				}
				records = append(records, []string{category, name})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if len(records) == 0 {
		return nil, errors.New("no WAV samples found")
	}
	seen := map[string]bool{}
	hashes := map[string]string{}
	var result []sample
	for _, r := range records {
		category, name := r[0], r[1]
		id := strings.TrimSuffix(name, path.Ext(name))
		if !fs.ValidPath(name) || seen[id] || category == "" {
			return nil, fmt.Errorf("invalid or duplicate sample %q", name)
		}
		seen[id] = true
		s, err := readSample(files, name, ms)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if prev, ok := hashes[s.SHA256]; ok {
			return nil, fmt.Errorf("duplicate audio in %s and %s", name, prev)
		}
		hashes[s.SHA256] = name
		s.Sample, s.Category, s.Path = id, category, name
		result = append(result, s)
	}
	return result, nil
}

func readSample(files fs.FS, name string, ms int) (sample, error) {
	f, err := files.Open(name)
	if err != nil {
		return sample{}, err
	}
	defer func() { _ = f.Close() }()
	const limit = 128 << 20
	stat, err := f.Stat()
	if err != nil {
		return sample{}, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > limit {
		return sample{}, errors.New("expected a regular WAV of at most 128 MiB")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return sample{}, err
	}
	if len(b) > limit {
		return sample{}, errors.New("WAV too large")
	}
	format, raw, err := wav.Parse(b)
	if err != nil {
		return sample{}, err
	}
	ch, hz := format.Channels, format.Rate
	if hz != 32000 && hz != 44100 && hz != 48000 {
		return sample{}, fmt.Errorf("unsupported PCM format %+v", format)
	}
	count := int(format.Samples)
	if ms > 0 {
		count = min(count, ms*hz/1000)
	}
	start := loudest(raw, count, ch)
	window := slices.Clone(raw[start*ch : (start+count)*ch])
	samples := pcmBytes(window)
	return sample{Source: Source{Start: start, Frames: count, Rate: hz, Channels: ch, SHA256: fmt.Sprintf("%x", sha256.Sum256(samples))}, pcm: window}, nil
}

// Choose the highest-energy source window, before encoding. Ties keep the
// earliest frame. This avoids measuring a lead-in of silence on long tracks.
func loudest(pcm []int16, count, ch int) int {
	var sum, best int64
	pos := 0
	for i, x := range pcm {
		sum += int64(x) * int64(x)
		if i >= count*ch {
			y := int64(pcm[i-count*ch])
			sum -= y * y
		}
		if (i+1)%ch == 0 && i+1 >= count*ch && sum > best {
			pos = (i+1)/ch - count
			best = sum
		}
	}
	return pos
}

func pcmBytes(v []int16) []byte {
	b := make([]byte, len(v)*2)
	for i, x := range v {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(x))
	}
	return b
}
