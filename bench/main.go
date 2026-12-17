// Command bench measures prepared game-audio streams on a single Go P.
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/kefniark/paku/bench/internal/report"
	"github.com/kefniark/paku/bench/internal/suite"
)

func rows(w io.Writer, r suite.Results) error {
	c := csv.NewWriter(w)
	if err := c.Write([]string{"sample", "category", "codec", "frames", "rate", "channels", "encoded_bytes", "snr_db", "buffer_p50_ns", "buffer_p99_ns", "full_decode_ns", "allocated_bytes", "allocs", "live_bytes",
		"zimtohrli", "worst_200ms_zimtohrli", "distance_start_ms", "distance_channel", "gain_divisor",
		"worst_20ms_snr_db", "snr_start_ms", "snr_channel", "stereo_shift_db"}); err != nil {
		return err
	}
	for _, a := range r.Rows {
		db := "lossless"
		if a.SNR != nil {
			db = strconv.FormatFloat(*a.SNR, 'f', 6, 64)
		}
		values := []string{a.Sample, a.Category, a.Codec, strconv.Itoa(a.Frames), strconv.Itoa(a.Rate), strconv.Itoa(a.Channels), strconv.Itoa(a.Bytes), db}
		for _, v := range []int64{int64(a.P50NS), int64(a.P99NS), int64(a.DecodeNS), a.AllocBytes, a.Allocs, a.LiveBytes} {
			values = append(values, strconv.FormatInt(v, 10))
		}
		number := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
		var extra [9]string
		if a.Distance != nil && a.WorstDistance != nil {
			extra[0], extra[1], extra[2], extra[3], extra[4] = number(*a.Distance), number(*a.WorstDistance), number(a.DistanceMS), strconv.Itoa(a.DistanceChannel), number(a.GainDivisor)
		}
		if a.WorstSNR != nil {
			extra[5], extra[6], extra[7] = number(*a.WorstSNR), number(a.SNRMS), strconv.Itoa(a.SNRChannel)
		}
		if a.StereoDelta != nil {
			extra[8] = number(*a.StereoDelta)
		}
		if err := c.Write(append(values, extra[:]...)); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}

func complexityRows(w io.Writer, r suite.Results) error {
	c := csv.NewWriter(w)
	if err := c.Write([]string{"codec", "core", "format", "playback", "decisions", "functions"}); err != nil {
		return err
	}
	for _, item := range r.Complexity {
		row := []string{item.Codec}
		for _, stage := range []string{"Core", "Format", "Playback"} {
			// Earlier reports only have a total or a different breakdown.
			cell := ""
			if count, ok := item.ByStage[stage]; ok {
				cell = strconv.Itoa(count)
			}
			row = append(row, cell)
		}
		if err := c.Write(append(row, strconv.Itoa(item.Decisions), strconv.Itoa(item.Functions))); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}

func readResults(path string) (suite.Results, error) {
	var r suite.Results
	b, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return r, err
	}
	if len(r.Rows) == 0 || len(r.Sources) == 0 {
		return r, fmt.Errorf("empty report in %s", path)
	}
	// Saved reports used a different label. Keep comparisons with earlier measurements working.
	label := func(name string) string { return strings.Replace(name, "QOA++", suite.Paku, 1) }
	for i := range r.Rows {
		r.Rows[i].Codec = label(r.Rows[i].Codec)
	}
	for i := range r.Complexity {
		r.Complexity[i].Codec = label(r.Complexity[i].Codec)
	}
	for i := range r.Voices {
		r.Voices[i].Codec = label(r.Voices[i].Codec)
	}
	return r, nil
}

func run() error {
	input := flag.String("data", "", "directory produced by cmd/prepare")
	saved := flag.String("results", "", "rebuild the dashboard from results.json without measuring again")
	out := flag.String("out", "", "new directory for HTML, CSV and JSON")
	repeats := flag.Int("repeats", 5, "decode passes per clip and timing metric")
	buffer := flag.Int("buffer", 128, "frames per playback buffer")
	voices := flag.Int("voices", 128, "simultaneous mono voices, or 0 to omit workload")
	callbacks := flag.Int("callbacks", 320, "back-to-back callbacks in the voice workload")
	previous := flag.String("previous", "", "optional results.json from the same corpus for direct Paku comparison")
	zimtohrli := flag.String("zimtohrli", "", "Python executable with pinned Zimtohrli bindings for offline perceptual scoring (requires -data)")
	flag.Parse()
	if (*input == "") == (*saved == "") || *out == "" || flag.NArg() != 0 || (*saved != "" && *zimtohrli != "") {
		flag.Usage()
		return fmt.Errorf("specify -out and one of -data or -results")
	}
	if _, err := os.Stat(*out); !os.IsNotExist(err) {
		return fmt.Errorf("choose a new output directory")
	}
	var r suite.Results
	var err error
	if *saved != "" {
		r, err = readResults(*saved)
	} else {
		r, err = suite.Run(*input, *repeats, *buffer, *voices, *callbacks, *zimtohrli)
	}
	if err != nil {
		return err
	}
	if *previous != "" {
		prior, err := readResults(*previous)
		if err != nil {
			return err
		}
		if err := r.AddPrevious(prior); err != nil {
			return err
		}
	}
	if err := os.Mkdir(*out, 0755); err != nil {
		return err
	}
	for name, write := range map[string]func(io.Writer) error{
		"index.html":       func(w io.Writer) error { return report.Write(w, r) },
		"results.json":     func(w io.Writer) error { return json.NewEncoder(w).Encode(r) },
		"measurements.csv": func(w io.Writer) error { return rows(w, r) },
		"complexity.csv":   func(w io.Writer) error { return complexityRows(w, r) },
	} {
		f, err := os.Create(filepath.Join(*out, name))
		if err != nil {
			return err
		}
		err = write(f)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	fmt.Printf("Wrote %d measurements to %s\n", len(r.Rows), *out)
	return nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
