package suite

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/kefniark/paku"
	"github.com/kefniark/paku/bench/internal/mp3"
	"github.com/kefniark/paku/bench/internal/qoa"
	"github.com/kefniark/paku/bench/internal/sea"
)

const (
	PCM    = "PCM16"
	QOA    = "QOA"
	Search = "QOA search"
	SEA    = "SEA"
	MP3    = "MP3"
	Paku   = "Paku"
)

var Codecs = []string{PCM, QOA, Search, SEA, MP3, Paku}

type Entry struct {
	Source
	Hashes map[string]string
}
type Index struct {
	Codecs  []string // File slots in the prepared corpus, in order.
	MS      int
	LAME    string
	Entries []Entry
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func packetPath(dir string, i, j int) string {
	return filepath.Join(dir, fmt.Sprintf("%04d-%02d.bin", i, j))
}

// Prepare builds a fresh set of complete encoded streams. The index goes
// last, so interrupted runs cannot be mistaken for a complete data set.
func Prepare(input, manifest, dir string, ms, jobs int) error {
	if ms < 0 || ms > 30000 || jobs < 1 || jobs > 64 {
		return fmt.Errorf("invalid duration or worker count")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		return fmt.Errorf("choose a new output directory, %s already exists or is inaccessible", dir)
	}
	version, err := exec.Command("lame", "--version").Output()
	if err != nil {
		return fmt.Errorf("LAME required: %w", err)
	}
	samples, err := load(input, manifest, ms)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Loaded %d clips. Encoding with %d workers.\n", len(samples), jobs)
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	idx := Index{Codecs: Codecs, MS: ms, LAME: strings.SplitN(string(version), "\n", 2)[0], Entries: make([]Entry, len(samples))}
	queue := make(chan int, len(samples))
	for i := range samples {
		queue <- i
	}
	close(queue)
	var wg sync.WaitGroup
	errs := make(chan error, jobs)
	for range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range queue {
				s := samples[i]
				entry := Entry{s.Source, map[string]string{}}
				for j, name := range Codecs {
					data, err := s.encode(name)
					if err == nil {
						err = os.WriteFile(packetPath(dir, i, j), data, 0644)
					}
					if err != nil {
						errs <- fmt.Errorf("%s %s: %w", s.Sample, name, err)
						return
					}
					entry.Hashes[name] = digest(data)
				}
				idx.Entries[i] = entry
				fmt.Fprintln(os.Stderr, "Encoded", s.Sample)
			}
		}()
	}
	wg.Wait()
	close(errs)
	if err := <-errs; err != nil {
		return err
	}
	b, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "index.json"), b, 0644)
}

func (s sample) encode(codec string) ([]byte, error) {
	switch codec {
	case PCM:
		return pcmBytes(s.pcm), nil
	case QOA, Search:
		mode := qoa.Greedy
		if codec == Search {
			mode = qoa.Search
		}
		return qoa.Encode(s.pcm, s.Rate, s.Channels, mode)
	case SEA:
		return sea.Encode(s.pcm, s.Rate, s.Channels)
	case MP3:
		return mp3.Encode(s.pcm, s.Rate, s.Channels)
	case Paku:
		if s.Channels == 2 {
			return paku.EncodeStereo(s.pcm, s.Rate)
		}
		return paku.Encode(s.pcm, s.Rate)
	}
	return nil, fmt.Errorf("unknown codec %q", codec)
}
