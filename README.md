[![Paku パクッ — A tiny audio codec for games.](branding/paku.svg)](https://kefniark.github.io/paku/)

**Paku** is a small, lossy audio codec for games built on
[Quite OK Audio (QOA)](https://qoaformat.org/). Across 122 test clips,
Paku used **30% less space than QOA**.

- **Tiny decoder** built on simple integer math.
- **Low CPU and RAM use** with no heap allocations during playback.
- **Low latency** when starting, seeking or looping sounds.
- **100+ sounds at once** in our [Go playback benchmark](https://kefniark.github.io/paku/performance/#playback).

Encode a WAV with `paku encode effect.wav`. Play it back in Go, Zig, C, C++,
C# or WebAssembly.

**[Download the Paku CLI](https://github.com/kefniark/paku/releases)** · **[Hear Paku and get started](https://kefniark.github.io/paku/)**

[Performance](https://kefniark.github.io/paku/performance/) · [Quality](https://kefniark.github.io/paku/quality/) · [File specification](https://kefniark.github.io/paku/specification/) · [Decoders](https://kefniark.github.io/paku/decoders/) · [Benchmark](https://kefniark.github.io/paku/benchmark/) · [MIT license](LICENSE)

## Why games?

Games often decode MP3 or Opus sound effects ahead of time to keep
playback latency low. Storing the uncompressed PCM in memory can turn
a small sound bank into a large part of a game's RAM budget.

Like QOA, Paku decodes sounds as they play. Multiple voices share one
compressed copy of a clip in memory, each with its own playback position.
Sounds can start quickly and CPU use stays low even when many voices overlap.

## Where Paku fits

Paku averaged **200 kb/s** in our stereo benchmark, compared with **285 kb/s**
for QOA and SEA. Farther left means smaller files. Each step up represents
10× as many decisions in the Go decoder code (used to measure complexity).

![Paku, QOA, SEA and ADPCM cluster in the tens of decoder decisions. MP3 and Vorbis have over 300 each and Opus about 1,200.](branding/codec-map.svg)

*Chart inspired by [QOA’s original](https://phoboslab.org/log/2023/02/qoa-time-domain-audio-compression).*
