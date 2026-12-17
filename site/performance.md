# Performance

With 128 sounds playing at once, the Go decoder used 1.9% of one CPU core and 0.45 MiB of heap for the clips and voices combined.

## Playback

Each voice read 128 frames per callback at 48 kHz. That leaves 2.67 ms for the entire audio callback. Paku decoded all 128 voices in **61 µs at the 99th percentile**.

| Decoder | Total heap | Per voice | CPU | Buffer p99 | Start | Seek |
|---|---:|---:|---:|---:|---:|---:|
| PCM16 | 2.73 MiB | 32 B | 0.6% | 25 µs | 0.20 µs | 0.13 µs |
| **Paku** | **0.45 MiB** | **24 B** | **1.9%** | **61 µs** | **0.46 µs** | **1.96 µs** |
| QOA | 0.59 MiB | 128 B | 5.8% | 175 µs | 1.33 µs | 24.3 µs |
| ADPCM | 4.34 MiB | 28.4 KiB | 4.1% | 191 µs | 21.8 µs | 13.8 µs |
| Vorbis | 22.11 MiB | 173.7 KiB | 23.6% | 865 µs | 766 µs | 666 µs |
| Opus | 21.18 MiB | 167.2 KiB | 37.3% | 1,258 µs | 159 µs | 1,401 µs |
| MP3 | 4.30 MiB | 32.2 KiB | 87.5% | 2,771 µs | 327 µs | 969 µs |

The voices shared 29 one-second mono clips. Total heap includes the compressed data, indexes and voices. Per-voice heap is the extra retained memory for each reader in this workload. Start and seek include the first 128 frames of output.

For sample-accurate seeks, the Opus reader decoded from the beginning of each clip. The MP3 reader usually started a few frames before the target. These choices affect seek times. We measured CPU usage during continuous playback in a separate pass.

The table gives the median of three runs per decoder on a Ryzen 7 5700U running Linux and Go 1.27.4. Each decoder ran on one logical CPU. The test excludes mixing, resampling, device latency and disk access. Results depend on the library and bitrate. See the [playback methodology](https://github.com/kefniark/paku/blob/main/bench/README.md#game-playback-comparison) for the exact settings.

## Seeking and looping

Paku builds a small index when a clip opens. Every 960 frames, the [packet](../conformance/format.md#channel-stream) stores enough history to resume decoding. A random seek reconstructs at most 959 frames per channel, even near the end of a long music track.

For a repeating sound, copy the voice at the loop point. Restoring the copy skips the seek entirely. The Go decoder needs no heap allocation for reading, seeking or restoring a voice after opening the clip.

## Encoding cost

Paku spends CPU time offline to explore alternative predictions and corrections. In a one-hour stereo test, it used about **10× the CPU time of MP3** and **15× that of QOA**. Parallel encoding kept elapsed time under a minute on a 16-thread Ryzen 7 5700U.

| Encoder | Elapsed | CPU time | File size |
|---|---:|---:|---:|
| **Paku** | **43.83 s** | **503.51 s** | **88.35 MB** |
| QOA | 34.33 s | 34.48 s | 128.25 MB |
| MP3 | 51.75 s | 51.74 s | 57.60 MB |

This single run used 14 music excerpts repeated to fill an hour at 44.1 kHz. It measured an earlier encoder before the latest stereo tuning. QOA used greedy search and MP3 used LAME at 128 kb/s. CPU time sums work across threads. On a shared build machine, expect longer elapsed times.
