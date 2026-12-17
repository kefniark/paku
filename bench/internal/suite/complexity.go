package suite

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/kefniark/paku/bench/internal/complexity"
)

type Complexity struct {
	Codec, Details       string
	Functions, Decisions int
	Limit                int            `json:",omitempty"`
	ByStage              map[string]int `json:",omitempty"`
}

const (
	core          = complexity.Core
	format        = complexity.Format
	playbackStage = complexity.Playback
)

// Both readers charge the same predictor. Tables initialized at package
// startup are static data.
func lmsBudget(file string) (complexity.Budget, error) {
	b := complexity.NewBudget()
	if err := b.AddNamed("internal/lms/lms.go", core, "State.Predict State.Update Clamp"); err != nil {
		return b, err
	}
	err := b.AddFile(file, func(name string) string {
		switch name {
		case "Decoder.decode":
			return core
		case "Decoder.Read":
			return playbackStage
		default:
			return format
		}
	})
	return b, err
}

// Count the full pinned library, including seek support, even though the
// workload only reads sequentially. Assign mixed functions by primary task.
func mp3Stage(file, name string) string {
	switch filepath.ToSlash(filepath.Dir(file)) {
	case ".":
		if name == "source.skipTags" {
			return format
		}
		return playbackStage
	case "internal/frameheader", "internal/sideinfo":
		return format
	case "internal/frame":
		if name == "Read" || name == "readCRC" {
			return format
		}
	case "internal/maindata":
		if name == "read" { // Bit reservoir
			return format
		}
	}
	return core
}

func mp3Budget() (complexity.Budget, error) {
	b := complexity.NewBudget()
	root, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/hajimehoshi/go-mp3").Output()
	if err != nil || len(root) == 0 {
		return b, fmt.Errorf("locating pinned go-mp3 module: %v", err)
	}
	dir := strings.TrimSpace(string(root))
	for _, pat := range []string{"*.go", "internal/*/*.go"} {
		files, err := filepath.Glob(filepath.Join(dir, pat))
		if err != nil {
			return b, err
		}
		if len(files) == 0 {
			return b, fmt.Errorf("missing go-mp3 sources matching %s", pat)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			file, err := filepath.Rel(dir, path)
			if err != nil {
				return b, err
			}
			if err := b.AddFile(path, func(name string) string { return mp3Stage(file, name) }); err != nil {
				return b, err
			}
		}
	}
	return b, nil
}

func complexities() ([]Complexity, error) {
	paku, err := complexity.Measure("..")
	if err != nil {
		return nil, err
	}
	if err := paku.Check(); err != nil {
		return nil, err
	}
	qoa, err := lmsBudget("internal/qoa/decode.go")
	if err != nil {
		return nil, err
	}
	sea, err := lmsBudget("internal/sea/sea.go")
	if err != nil {
		return nil, err
	}
	mp, err := mp3Budget()
	if err != nil {
		return nil, err
	}
	pcm := complexity.NewBudget()
	// Raw PCM needs only byte unpacking. The reader implements the suite API.
	if err := pcm.AddNamed("internal/suite/decode.go", core, "unpackPCM"); err != nil {
		return nil, err
	}

	var result []Complexity
	for _, codec := range Codecs {
		c := Complexity{Codec: codec}
		var b complexity.Budget
		switch codec {
		case PCM:
			b = pcm
			c.Details = "Little-endian PCM16. No codec history."
		case QOA, Search:
			b = qoa
			c.Details = "In-memory QOA, mono or stereo. One 64-bit word per 20-sample slice, shared four-tap prediction."
		case SEA:
			b = sea
			c.Details = "In-memory SEA default CBR. Separate packed scales and residuals, same four-tap prediction as QOA."
		case MP3:
			b = mp
			c.Details = "Full go-mp3 source includes seek, bit reservoir, Huffman decoding, stereo processing and synthesis."
		case Paku:
			b = paku
			c.Limit = complexity.Limit
			c.Details = "Paku with one-, two- and three-bit residuals, indexed seeking and optional mid/side stereo."
		default:
			return nil, fmt.Errorf("missing decoder scope for %s", codec)
		}
		c.ByStage, c.Decisions, c.Functions = b.ByStage, b.Decisions, b.Functions
		result = append(result, c)
	}
	return result, nil
}
