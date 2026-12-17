package suite

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
)

//go:embed score_zimtohrli.py
var binding string

// Keep the external model and any competing work out of every timed pass.
// Each worker compares one recording at a time, including the PCM control.
func (r *Results) perceptual(all [][]packet, python string) error {
	fmt.Fprintln(os.Stderr, "Scoring Zimtohrli after playback")
	const parallel = 4
	var wg sync.WaitGroup
	errs := make([]error, len(all))
	for start := range min(parallel, len(all)) {
		wg.Go(func() {
			for i := start; i < len(all); i += parallel {
				set := all[i]
				rows := r.Rows[i*len(Codecs) : (i+1)*len(Codecs)]
				if err := scoreSet(python, set, rows); err != nil {
					errs[i] = fmt.Errorf("scoring %s with Zimtohrli: %w", rows[0].Sample, err)
					return
				}
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	r.Notes = append(r.Notes, "Zimtohrli 0.2.1.post1 measures distance to PCM, averaged across channels. Lower is better. SoXR VHQ resamples to 48 kHz with one shared gain per clip. Worst distance uses 200 ms per channel every 50 ms including the tail. Clips under 100 ms have no model score. Check audible differences by ear.")
	return nil
}

func scoreSet(python string, set []packet, rows []Row) error {
	s := set[0].info
	// Allow enough context for the model's six analysis frames.
	if s.Frames*10 < s.Rate {
		return nil
	}
	var pcm bytes.Buffer
	buf := make([]int16, s.Frames*s.Channels)
	for _, p := range set {
		if err := p.decode(buf, len(buf), nil); err != nil {
			return err
		}
		pcm.Write(pcmBytes(buf))
	}
	cmd := exec.Command(python, "-c", binding, strconv.Itoa(s.Rate), strconv.Itoa(s.Channels), strconv.Itoa(len(set)))
	cmd.Stdin = &pcm
	cmd.Env = append(os.Environ(), "OPENBLAS_NUM_THREADS=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("%w %s", err, stderr.String())
	}
	return applyDistances(rows, out)
}

func applyDistances(rows []Row, out []byte) error {
	var scores []struct {
		Distance, WorstDistance *float64
		DistanceMS              float64
		DistanceChannel         int
		GainDivisor             float64
	}
	if err := json.Unmarshal(out, &scores); err != nil {
		return err
	}
	if len(scores) != len(rows) {
		return errors.New("wrong number of perceptual scores")
	}
	for i, s := range scores {
		r := &rows[i]
		if s.Distance == nil || s.WorstDistance == nil || s.DistanceChannel < 1 || s.DistanceChannel > r.Channels ||
			s.DistanceMS < 0 || s.DistanceMS >= 1000*float64(r.Frames)/float64(r.Rate) || s.GainDivisor < 1 || s.GainDivisor != scores[0].GainDivisor {
			return fmt.Errorf("invalid perceptual scores for %s", r.Codec)
		}
		if r.SNR == nil && (*s.Distance != 0 || *s.WorstDistance != 0) {
			return fmt.Errorf("nonzero perceptual distance on lossless %s", r.Codec)
		}
		r.Distance, r.WorstDistance = s.Distance, s.WorstDistance
		r.DistanceMS, r.DistanceChannel, r.GainDivisor = s.DistanceMS, s.DistanceChannel, s.GainDivisor
	}
	return nil
}
