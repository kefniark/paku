# Benchmark

Compare file size, decoder complexity and playback costs, or run the same Go benchmark on your own sound bank.

## File size

Across 122 excerpts, Paku used **2,450,028 bytes** compared with **3,500,792 bytes** for QOA. That saves 30.02% including packet headers and stereo framing.

Paku targets 70% of the complete QOA file size for each sound. Very short clips can exceed that target because every channel needs a 110-byte header, a restart and at least one block.

## Decoder complexity

![Bitrate and Go decoder decisions for nine codecs](../branding/codec-map.svg)

The stereo set averaged 200 kb/s for Paku and about 285 kb/s for QOA and SEA. Moving left means smaller files. Each major step up represents ten times as many [decisions in the Go source](https://github.com/kefniark/paku/tree/main/bench/internal/complexity). This count estimates implementation complexity. See [performance](performance.md) for measured CPU costs.

Chart inspired by [QOA’s original comparison](https://phoboslab.org/log/2023/02/qoa-time-domain-audio-compression).

## Run the suite

Install the pinned tools with mise and put LAME 3.100 on your path. Download the [QOA samples](https://qoaformat.org/samples/qoa_test_samples_2023_02_18.zip) to `/tmp/qoa.zip`. Run these commands from the [repository](https://github.com/kefniark/paku) root.

```sh
mise install
mkdir -p bench/runs
mise exec -- go run -C bench ./cmd/prepare -input /tmp/qoa.zip -out runs/audio
mise exec -- go run -C bench . -data runs/audio -out report
mise run reports
```

Open `http://127.0.0.1:8765/` or the self-contained `bench/report/index.html`. The report also includes per-clip CSV data and a JSON file with settings and source hashes. Choose fresh output directories on each run.

The standard suite measures PCM16, greedy QOA, QOA with search, SEA, MP3 and Paku. The [128-voice comparison](performance.md#playback) used a separate playback test with additional decoders.

## Perceptual scoring

Pass `-zimtohrli /absolute/path/to/python` to the measurement command after installing the [scoring dependencies](https://github.com/kefniark/paku/blob/main/bench/README.md#optional-perceptual-scoring). The dashboard reports scaled distances. Lower values mean closer matches. The [quality comparison](quality.md) converts whole-clip distances to estimated MOS, where higher scores are better.

The [benchmark guide](https://github.com/kefniark/paku/blob/main/bench/README.md) covers custom WAV folders, sustained playback, encoding speed and comparing two runs.
