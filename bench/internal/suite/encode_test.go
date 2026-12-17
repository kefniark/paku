package suite

import (
	"fmt"
	"os"
	"testing"
)

// BenchmarkEncode times a complete clip, including training and finalization.
// Load and verify the prepared PCM once, outside the timed loops.
func BenchmarkEncode(b *testing.B) {
	dir := os.Getenv("PAKU_DATA")
	if dir == "" {
		b.Skip("set PAKU_DATA to an absolute prepared corpus directory")
	}
	_, sets, err := loadPackets(dir, []string{PCM})
	if err != nil {
		b.Fatal(err)
	}
	for i, set := range sets {
		p := set[0]
		b.Run(fmt.Sprintf("%03d/%dch", i, p.info.Channels), func(b *testing.B) {
			s := sample{Source: p.info, pcm: make([]int16, len(p.data)/2)}
			unpackPCM(s.pcm, p.data)
			duration := float64(s.Frames) / float64(s.Rate)
			for _, codec := range Codecs {
				if codec == PCM {
					continue
				}
				b.Run(codec, func(b *testing.B) {
					for b.Loop() {
						if _, err := s.encode(codec); err != nil {
							b.Fatal(err)
						}
					}
					b.ReportMetric(float64(b.N)*duration/b.Elapsed().Seconds(), "xRealtime")
				})
			}
		})
	}
}
