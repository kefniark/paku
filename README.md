[![Paku パクッ — A tiny audio codec for games.](branding/paku.svg)](https://kefniark.github.io/paku/)

**Paku** is a small, lossy audio codec for games built on
[Quite OK Audio (QOA)](https://qoaformat.org/). Across 122 test clips,
Paku used **30% less space than QOA**.

Encode WAV files with the Paku CLI. Play them back in Go, Zig, C, C++, C# or
WebAssembly.

**[Hear Paku and get started](https://kefniark.github.io/paku/)**

[Performance](https://kefniark.github.io/paku/performance/) · [Quality](https://kefniark.github.io/paku/quality/) · [File specification](https://kefniark.github.io/paku/specification/) · [Decoders](https://kefniark.github.io/paku/decoders/) · [Benchmark](https://kefniark.github.io/paku/benchmark/) · [MIT license](LICENSE)

## Why games?

A game can keep hundreds of sounds ready to play, even when only a few
are audible. Like QOA, Paku lets you keep those sounds compressed in
memory and decode just enough for the next audio buffer.

When the same effect plays several times in quick succession, each voice
keeps its own playback position and shares the same compressed clip.
After opening the clip, playback, seeking and looping require **no heap allocations**.

In our [playback benchmark](https://kefniark.github.io/paku/performance/#playback),
the Go decoder used **1.9% of one CPU core** for 128 simultaneous voices.

## Where Paku fits

Paku averaged **200 kb/s** in our stereo benchmark, compared with **285 kb/s**
for QOA and SEA. Farther left means smaller files. Each step up represents
10× as many decisions in the Go decoder code (used to measure complexity).

![Paku, QOA, SEA and ADPCM cluster in the tens of decoder decisions. MP3 and Vorbis have over 300 each and Opus about 1,200.](branding/codec-map.svg)

*Chart inspired by [QOA’s original](https://phoboslab.org/log/2023/02/qoa-time-domain-audio-compression).*
