// Command compare measures encoded sizes and reconstruction error on PCM WAV files.
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"

	"github.com/kefniark/paku"
	"github.com/kefniark/paku/bench/internal/qoa"
	"github.com/kefniark/paku/cmd/paku/wav"
)

var le = binary.LittleEndian

func baseline(f wav.Format, pcm []int16, mode qoa.Mode) (int, []int16, error) {
	data, err := qoa.Encode(pcm, f.Rate, f.Channels, mode)
	if err != nil {
		return 0, nil, err
	}
	r, err := qoa.NewDecoder(data, f.Rate, f.Channels, int(f.Samples))
	if err != nil {
		return 0, nil, err
	}
	out := make([]int16, len(pcm))
	n, err := r.Read(out)
	if err != nil {
		return 0, nil, err
	}
	if n != len(out) {
		return 0, nil, io.ErrUnexpectedEOF
	}
	return len(data), out, nil
}

func roundTrip(f wav.Format, pcm []int16) (int, []int16, error) {
	encode := paku.Encode
	if f.Channels == 2 {
		encode = paku.EncodeStereo
	}
	data, err := encode(pcm, f.Rate)
	if err != nil {
		return 0, nil, err
	}
	out := make([]int16, len(pcm))
	var n int
	if f.Channels == 2 {
		clip, err := paku.OpenStereo(data)
		if err != nil {
			return 0, nil, err
		}
		v, err := clip.At(0)
		if err != nil {
			return 0, nil, err
		}
		n = v.Read(out)
	} else {
		clip, err := paku.Open(data)
		if err != nil {
			return 0, nil, err
		}
		v, err := clip.At(0)
		if err != nil {
			return 0, nil, err
		}
		n = v.Read(out)
	}
	if n != len(out) {
		return 0, nil, io.ErrUnexpectedEOF
	}
	return len(data), out, nil
}

func report(file, model string, f wav.Format, pcm, out []int16, size int) {
	var energy, noise float64
	var peak int
	for i, x := range pcm {
		d := int(x) - int(out[i])
		energy += float64(x) * float64(x)
		noise += float64(d) * float64(d)
		peak = max(peak, d, -d)
	}
	fmt.Printf("%s\t%s\t%d\t%.3f\t%s\t%d\t%s\n", filepath.Base(file), model, size, 8*float64(size)/float64(len(pcm)), decibels(10*math.Log10(energy/noise)), peak, decibels(lowSNR(f, pcm, out)))
}

func decibels(value float64) string {
	if math.IsNaN(value) {
		return "undefined"
	}
	return fmt.Sprintf("%.3f", value)
}

// Compare the lower band independently of the encoder cost. Use a
// Hann-windowed sinc at 8 kHz and never filter across channels.
func lowSNR(f wav.Format, pcm, out []int16) float64 {
	const radius = 16
	var taps [2*radius + 1]float64
	cut := min(.5, 8000/float64(f.Rate))
	taps[radius] = 2 * cut
	for i := 1; i <= radius; i++ {
		a := math.Pi * float64(i)
		v := math.Sin(2*cut*a) / a * (.5 + .5*math.Cos(a/radius))
		taps[radius-i], taps[radius+i] = v, v
	}
	var energy, noise float64
	for i := range pcm {
		var x, d float64
		for k, h := range taps {
			j := i + (k-radius)*f.Channels
			if j >= 0 && j < len(pcm) {
				x += h * float64(pcm[j])
				d += h * (float64(pcm[j]) - float64(out[j]))
			}
		}
		energy += x * x
		noise += d * d
	}
	return 10 * math.Log10(energy/noise)
}

func compare(file, dir string, search bool) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	f, pcm, err := wav.Parse(data)
	if err != nil {
		return err
	}
	if err := listen(dir, file, "original", f, pcm); err != nil {
		return err
	}
	for _, ref := range []struct {
		name string
		mode qoa.Mode
	}{{"QOA", qoa.Greedy}, {"QOA-search", qoa.Search}} {
		if ref.mode == qoa.Search && !search {
			continue
		}
		size, out, err := baseline(f, pcm, ref.mode)
		if err != nil {
			return err
		}
		report(file, ref.name, f, pcm, out, size)
		if err := listen(dir, file, ref.name, f, out); err != nil {
			return err
		}
	}
	size, out, err := roundTrip(f, pcm)
	if err != nil {
		return err
	}
	report(file, "Paku", f, pcm, out, size)
	return listen(dir, file, "Paku", f, out)
}

func main() {
	search := flag.Bool("search", false, "also compare against the QOA search encoder")
	dir := flag.String("listen", "", "directory for aligned mono or stereo listening WAV files")
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	fmt.Println("file\tmodel\tbytes\tbits/sample\tSNR(dB)\tpeak error\tLP8k SNR(dB)")
	for _, file := range flag.Args() {
		if err := compare(file, *dir, *search); err != nil {
			fmt.Fprintln(os.Stderr, file, err)
			os.Exit(1)
		}
	}
}
