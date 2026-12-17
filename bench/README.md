# Audio codec benchmark

Compare Paku with raw PCM16, two QOA encoders, SEA and MP3. The benchmark
lives in its own Go module so the codec stays dependency-free. The
[single-file comparison tool](cmd/compare) and benchmark suite share the
[WAV reader](../cmd/paku/wav/wav.go) and [QOA reference codec](internal/qoa).

Run commands from the repository root. Paths after `-C bench` are relative
to `bench/`.

## Run the suite

Use the pinned Go toolchain and LAME 3.100 on `PATH`. Download the
[QOA test archive](https://qoaformat.org/samples/qoa_test_samples_2023_02_18.zip)
to `/tmp/qoa.zip`. Its SHA-256 is
`0b055c591e168876d5a0c4ae84751e5ea62386dfc6991a5e8b8c53e86b1dea95`.

```sh
mise install
mkdir -p bench/runs
mise exec -- go run -C bench ./cmd/prepare -input /tmp/qoa.zip -out runs/audio
mise exec -- go run -C bench . -data runs/audio -out report
mise run reports
```

Open [the dashboard](http://127.0.0.1:8765/) or forward port 8765 in
VS Code. You can also open `bench/report/index.html` directly. The server
exposes only the dashboard. It includes clip names and measurement data.

Each output directory must be new. `report/` contains the self-contained
`index.html`, per-clip `measurements.csv`, decoder `complexity.csv` and
`results.json` with host details, source hashes and excerpt positions.
Generated files in `runs/` and `report/` are ignored.

### Encoding speed

Time complete encodes from prepared PCM on one Go execution thread.
This example selects six one-second excerpts by their zero-based positions
in the standard manifest, with three mono and three stereo clips.

```sh
PAKU_DATA="$PWD/bench/runs/audio" mise exec -- go test -C bench ./internal/suite \
  -run '^$' -bench '^BenchmarkEncode$/^(010|036|052|006|062|018)$' -cpu=1 -benchtime=1x
```

`ns/op` measures time per clip. `xRealtime` is audio duration divided by
encoding time, so 2 means two seconds of audio encoded each second.
Input loading and hash checks run outside the timer. MP3 includes launching
LAME and piping the PCM and encoded bytes. Use the same clips and host
when comparing builds. To measure how the encoder scales on a 16-thread
host, replace `-cpu=1` with `-cpu=1,8,16`. For a whole suite run, use
`-bench '^BenchmarkEncode$'` and allow a longer test timeout.

### Inputs

The [manifest](suite.csv) selects 122 recordings including effects, UI,
speech, ambience, instruments, BGM and music. Preparation keeps the
highest-energy second at native rate, or the full clip if shorter. This
emphasizes active passages and underrepresents quiet tails.

To test your own WAVs, replace `-input /tmp/qoa.zip` with
`-input /absolute/audio -suite ""` and use one subdirectory per category.
Alternatively, supply a headerless `category,path` CSV with `-suite`.
Use distinct, non-silent mono or stereo integer WAVs at 32, 44.1 or 48 kHz
up to 128 MiB each. Only the top 16 bits are used. Set `-ms 0` for full
files and batch large collections to fit memory. Set `-voices 0` for a
corpus without long mono clips.

### Compare a change

Rebuild packets after encoder changes. For decoder-only work, reuse the
same packets while the format stays compatible. Keep hardware, Go version,
sources and timing settings the same. Select **Paku previous** as the
dashboard reference.

```sh
mise exec -- go run -C bench ./cmd/prepare -input /tmp/qoa.zip -out runs/new
mise exec -- go run -C bench . -data runs/new -previous report/results.json -out runs/diff
```

Open `bench/runs/diff/index.html` directly. To serve a comparison at the
usual address, use `runs/before` for the first report and `report` for the
comparison. Use `-results path/to/results.json` instead of `-data` to rebuild
a dashboard without audio or LAME.

## How to read a result

| Metric | Measurement |
| --- | --- |
| Size | Total encoded bytes including headers and padding. Excludes WAV containers and the benchmark index. |
| Decode | One Go execution thread, five passes per clip. Full decode includes opening. Buffer timing measures 128-frame reads from open clips. |
| Playback | 320 callbacks with 128 staggered mono voices. A miss takes at least 1 ms. Other codecs and runtime work share the process. |
| Memory | Full-decode heap allocations and estimated live bytes per reader after one buffer. Shared data, caller buffers and stack space are excluded from the live estimate. |
| SNR | Reference energy divided by squared error in dB. Means exclude exact matches. The worst active 20 ms window highlights local damage. |
| Stereo shift | Change in side/mid energy ratio in dB. Values closer to zero better preserve this ratio. |
| Complexity | [Source decisions](internal/complexity) exclude benchmark adapters. [Scopes](internal/suite/complexity.go) include Paku seeking and the full pinned MP3 decoder. |

[QOA](internal/qoa) uses greedy or four-path search with the same in-memory
decoder. [SEA](internal/sea) uses the three-bit CBR profile. LAME encodes
MP3 at 64 kbps mono or 128 kbps joint stereo. The [Go MP3 adapter](internal/mp3)
removes 1,105 frames of delay. The suite calls Paku through its public API.

## Game playback comparison

The [playback table](../site/performance.md#playback) comes from a
separate playback run on a Ryzen 7 5700U, Linux amd64, Go 1.27.4. Each
decoder ran in its own process pinned to one logical CPU with one Go
execution thread and GC enabled. The standard suite above covers five
formats and uses a sequential MP3 reader.

We took all 29 full one-second mono excerpts at 48 kHz from the
[standard set](suite.csv). The 128 voices shared those clips in rotation.
After the first buffer we staggered the voices by up to 6,912 frames to
spread compressed block boundaries across callbacks. The table reports
the median of three runs per decoder.

| Column | Measurement |
|---|---|
| Total heap | Estimated retained Go heap for the loaded clips, shared tables, indexes and 128 readers after one buffer. Excludes caller output, stacks and temporary allocations. |
| Per voice | Additional retained heap per reader, averaged over 128 voices after GC. Includes the Go wrapper and private decode buffers. |
| CPU | Process user and system CPU time divided by the audio duration of 320 callbacks, measured without per-callback timers. 100% means one core. |
| Buffer p99 | 99th percentile wall time to decode 128 frames for all voices in a separate 320-callback pass. Callbacks ran back to back without mixing or device I/O. |
| Start | Mean time to create a voice from a resident clip and read its first 128 frames, including decoder initialization. |
| Seek | Mean time to reposition an existing voice and read 128 frames. All 512 random targets per run matched sequential decoding sample for sample. |

Paku used its default Go build and public seek index. The QOA and SEA
benchmark readers jumped to the preceding 5,120-frame restart and decoded
the remaining prefix. PCM used a byte offset. LAME 3.100 encoded 64 kb/s
mono MP3. The indexed go-mp3 v0.3.4 reader accounted for 1,105 frames of
delay and decoded up to four extra frames of lead-in for accurate seeks.
One failed seek retried from the beginning, included in timing.

FFmpeg 7.0.2 encoded the other formats. WaxFlow (6ddab6013769) decoded
IMA WAV blocks (1,024 bytes), FLAC (level 5) and WavPack (4,096-frame
blocks) using a shared block index. The complexity chart uses a different
FLAC decoder. Ogg Vorbis used quality 4 and oggvorbis v1.0.6 with
`SetPosition`. Opus used 64 kb/s and Pion Opus v0.1.0. For exact output
we restarted Opus at the beginning of the clip and decoded up to the
target. That cost grows with the distance from the start.

These settings compare playback costs at different bitrates and quality
levels. Buffer sizes and retained memory can vary widely between libraries
implementing the same format.

## Optional perceptual scoring

Add `-zimtohrli /absolute/path/to/python` to both measurement runs. Only
this step requires Python. For example, on Linux with Python 3.10 available
through uv, run the following after preparing the audio.

```sh
mise exec uv@0.13.7 -- uv venv --python 3.10 bench/runs/scorer
mise exec uv@0.13.7 -- uv pip install --python bench/runs/scorer/bin/python --only-binary :all: zimtohrli==0.2.1.post1 numpy==2.2.6 soxr==0.5.0.post1
mise exec -- go run -C bench . -data runs/audio -zimtohrli "$PWD/bench/runs/scorer/bin/python" -out runs/scored
```

After timing, the [scorer](internal/suite/score_zimtohrli.py) resamples
to 48 kHz with a shared gain. Lower Zimtohrli distances are better.
Inspect both the channel average and the worst 200 ms passage, sampled
every 50 ms. Clips below 100 ms have no score. The dashboard scales
distances by one million. Use the results to choose passages for blind
listening. A model score alone cannot establish audibility.

## Sustained playback

Run Paku in isolation with GC enabled. This exercises 64 mono and 64
stereo voices, 128 frames at a time, including seeks and loop restores.
All clips must have at least 4,096 frames. The absolute data path matters
because Go runs the benchmark in its package directory.

```sh
PAKU_DATA="$PWD/bench/runs/audio" mise exec -- go test -C bench -run '^$' -cpu=1 -bench '^BenchmarkPakuPlayback$' -benchtime=12000x -count=1 -v ./internal/suite
```

Repeat with `GOEXPERIMENT=simd` and compare checksums. Read `total-allocs`
and `total-B` across all timed callbacks, since per-operation averages can
round down to zero. Use `1350000x` for an hour of frames at 48 kHz. Callbacks
run back to back without mixing, resampling, device scheduling or I/O.
