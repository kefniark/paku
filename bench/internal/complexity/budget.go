package complexity

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Limit applies once to the complete Paku decoder.
const (
	Limit    = 50
	Core     = "Core"
	Format   = "Format"
	Playback = "Playback"
)

type Budget struct {
	Functions, Decisions int
	ByStage              map[string]int
}

func NewBudget() Budget {
	return Budget{ByStage: map[string]int{Core: 0, Format: 0, Playback: 0}}
}

// AddFile counts each declared function once.
func (b *Budget) AddFile(path string, classify func(string) string) error {
	return inspect(path, func(name string, n int) {
		b.Functions++
		b.Decisions += n
		b.ByStage[classify(name)] += n
	})
}

// AddNamed selects decoder functions from a shared source file.
func (b *Budget) AddNamed(file, group, names string) error {
	f, n, err := countNamed(file, names)
	if err != nil {
		return err
	}
	b.ByStage[group] += n
	b.Functions += f
	b.Decisions += n
	return nil
}

func (b Budget) Check() error {
	if b.Decisions > Limit {
		return fmt.Errorf("decoder exceeds the Paku budget at %d/%d decisions, simplify by at least %d before adding this change (%v)", b.Decisions, Limit, b.Decisions-Limit, b.ByStage)
	}
	return nil
}

// Stages are for reporting. Moving code between stages never changes the cap.
func stage(name string) string {
	switch name {
	case "Open", "OpenStereo", "levels", "inRange":
		return Format
	case "Voice.Read", "Clip.At", "StereoVoice.Read", "StereoClip.At", "midSideVectors":
		return Playback
	default:
		return Core
	}
}

// Measure counts only the Paku library decoder. The benchmark and CLI
// live outside the root package and do not contribute to its budget.
func Measure(root string) (Budget, error) {
	b := NewBudget()
	entries, err := os.ReadDir(root)
	if err != nil {
		return b, err
	}
	for _, entry := range entries {
		file := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			continue
		}
		// The offline encoder is isolated in these files. Count all
		// other files, including both scalar and SIMD build variants.
		switch file {
		case "encode.go", "training.go", "search.go", "shaping.go", "allocation.go":
			continue
		}
		if err := b.AddFile(filepath.Join(root, file), stage); err != nil {
			return b, err
		}
	}
	return b, nil
}
