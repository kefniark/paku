package suite

import (
	"errors"
	"slices"
)

// AddPrevious adds just the previous candidate. Require matching sources,
// timing settings and host, even when the previous report was itself a diff.
func (r *Results) AddPrevious(prev Results) error {
	const label = Paku + " previous"
	for _, row := range r.Rows {
		if row.Codec == label {
			return errors.New("report already contains a previous run")
		}
	}
	if r.Host != prev.Host || r.Go != prev.Go || r.Buffer != prev.Buffer || r.Repeats != prev.Repeats ||
		r.MS != prev.MS || !slices.Equal(r.Sources, prev.Sources) {
		return errors.New("previous report differs in host, Go, timing settings or source audio")
	}
	var rows []Row
	// The external model uses absolute levels. A different resampling peak
	// can change the common gain for an entire recording between runs.
	gains := make(map[string]float64)
	for _, row := range r.Rows {
		if row.Codec == Paku && row.Distance != nil {
			gains[row.Sample] = row.GainDivisor
		}
	}
	skipped := false
	for _, row := range prev.Rows {
		if row.Codec != Paku {
			continue
		}
		if len(rows) >= len(r.Sources) {
			return errors.New("extra Paku row in previous report")
		}
		s := r.Sources[len(rows)]
		if row.Sample != s.Sample || row.Category != s.Category || row.Channels != s.Channels || row.Rate != s.Rate || row.Frames != s.Frames {
			return errors.New("previous Paku row does not match source")
		}
		if gain, ok := gains[row.Sample]; ok && row.Distance != nil && row.GainDivisor != gain {
			row.Distance, row.WorstDistance = nil, nil
			row.GainDivisor, row.DistanceMS, row.DistanceChannel = 0, 0, 0
			skipped = true
		}
		row.Codec = label
		rows = append(rows, row)
	}
	var levels []Complexity
	for _, c := range prev.Complexity {
		if c.Codec == Paku {
			c.Codec = label
			levels = append(levels, c)
		}
	}
	var voices []Voices
	for _, v := range prev.Voices {
		if v.Codec == Paku {
			v.Codec = label
			voices = append(voices, v)
		}
	}
	if len(rows) != len(r.Sources) || len(levels) != 1 {
		return errors.New("incomplete previous report")
	}
	if (len(r.Voices) == 0 && len(voices) != 0) || (len(r.Voices) > 0 && (len(voices) != 1 || voices[0].Count != r.Voices[0].Count || voices[0].Callbacks != r.Voices[0].Callbacks)) {
		return errors.New("previous playback workload differs")
	}
	r.Rows = append(r.Rows, rows...)
	if skipped {
		r.Notes = append(r.Notes, "Previous Zimtohrli scores are omitted where resampling gain changed between runs.")
	}
	r.Complexity = append(r.Complexity, levels...)
	r.Voices = append(r.Voices, voices...)
	r.Notes = append(r.Notes, "Paku previous comes from a separate run on matching input and settings. Timing differences include run-to-run variation.")
	return nil
}
