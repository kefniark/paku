package suite

import (
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/kefniark/paku"
)

// BenchmarkPakuPlayback exercises already-open clips through the public API.
// Run this benchmark alone with -cpu=1. Runtime counters are process-wide.
func BenchmarkPakuPlayback(b *testing.B) {
	dir := os.Getenv("PAKU_DATA")
	if dir == "" {
		b.Skip("set PAKU_DATA to an absolute prepared corpus directory")
	}
	_, sets, err := loadPackets(dir, []string{Paku})
	if err != nil {
		b.Fatal(err)
	}
	var mono []*paku.Clip
	var stereo []*paku.StereoClip
	for _, set := range sets {
		p := set[0]
		if err := p.admit(); err != nil {
			b.Fatal(err)
		}
		if p.info.Frames < 4096 {
			b.Fatalf("%s is too short for the seek workload", p.info.Sample)
		}
		if p.mono != nil {
			mono = append(mono, p.mono)
		} else {
			stereo = append(stereo, p.stereo)
		}
	}
	if len(mono) == 0 || len(stereo) == 0 {
		b.Fatal("mixed playback needs both mono and stereo clips")
	}

	const voices, frames = 128, 128
	var m, mLoop [voices / 2]paku.Voice
	var s, sLoop [voices / 2]paku.StereoVoice
	var out [voices][2 * frames]int16
	for j := range m {
		a, c := mono[j%len(mono)], stereo[j%len(stereo)]
		mLoop[j], _ = a.At(2 * j * 17)
		sLoop[j], _ = c.At((2*j + 1) * 17)
		m[j], _ = a.At((2 * j * 373) % 4096)
		s[j], _ = c.At(((2*j + 1) * 373) % 4096)
	}

	var loops, misses int
	var checksum uint64
	run := func(times []int64) {
		for i := range times {
			start := time.Now()
			// Seek one voice every eight callbacks, alternating channels.
			pos, j := (i%4096*389)%4096, (i/16)%len(m)
			switch i % 16 {
			case 0:
				m[j], _ = mono[j%len(mono)].At(pos)
			case 8:
				s[j], _ = stereo[j%len(stereo)].At(pos)
			}
			for j := range m {
				single, pair := out[2*j][:frames], out[2*j+1][:]
				if n := m[j].Read(single); n < len(single) {
					m[j] = mLoop[j]
					if n+m[j].Read(single[n:]) != len(single) {
						b.Fatal("short mono read")
					}
					loops++
				}
				if n := s[j].Read(pair); n < len(pair) {
					s[j] = sLoop[j]
					if n+s[j].Read(pair[n:]) != len(pair) {
						b.Fatal("short stereo read")
					}
					loops++
				}
				checksum += uint64(uint16(single[113])) + uint64(uint16(pair[113]))
			}
			times[i] = time.Since(start).Nanoseconds()
			if times[i] >= 1e6 {
				misses++
			}
		}
	}

	times := make([]int64, b.N)
	var before, after runtime.MemStats
	runtime.GC()
	run(times[:min(len(times), 1024)])
	loops, misses, checksum = 0, 0, 0
	b.ReportAllocs()
	b.ResetTimer()
	runtime.ReadMemStats(&before)
	run(times)
	runtime.ReadMemStats(&after)
	b.StopTimer()
	slices.Sort(times)
	b.ReportMetric(float64(after.Mallocs-before.Mallocs), "total-allocs")
	b.ReportMetric(float64(after.TotalAlloc-before.TotalAlloc), "total-B")
	b.ReportMetric(float64(after.NumGC-before.NumGC), "GCs")
	b.ReportMetric(float64(loops), "loops")
	b.ReportMetric(float64(misses), "misses")
	b.ReportMetric(percentile(times, 99)/1000, "us/p99")
	b.ReportMetric(float64(times[len(times)-1])/1000, "us/max")
	b.Logf("%d mono and %d stereo sources, %d seeks, checksum %d", len(mono), len(stereo), (b.N+7)/8, checksum)
	b.Logf("heap bytes %d -> %d, stack bytes %d -> %d", before.HeapAlloc, after.HeapAlloc, before.StackInuse, after.StackInuse)
}
