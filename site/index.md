# A tiny audio codec for **games.**

Paku builds on [Quite OK Audio](https://qoaformat.org/) (QOA) to shrink your sound bank. Encode once at build time, then play, seek and loop sounds without allocating memory.

[Get started](#quick-start) [View benchmark](benchmark.md)

---

- [**30% smaller** than QOA across 122 clips](benchmark.md)
- [**1.9% CPU** on one core with 128 voices](performance.md)
- [**Zero allocations** during playback and seeking](../decoders/README.md)

---

## Quick start

Download the [Paku CLI](https://github.com/kefniark/paku/releases) ZIP for your operating system and CPU. Choose `x64` for Intel or AMD and `arm64` for Apple silicon or other 64-bit Arm devices. Extract the archive and put `paku` (or `paku.exe` on Windows) on your PATH.

The CLI runs without Go installed. To run from the [source tree](https://github.com/kefniark/paku) with Go 1.27 or later, replace `paku` in the commands below with `go run ./cmd/paku`.

### Encode one sound

```sh
paku encode effect.wav
```

Paku chooses the encoding settings automatically and creates `effect.paku` next to the WAV. Store the channel count alongside the packet so your [decoder](../decoders/README.md) knows how to open it.

### Encode a sound bank

```sh
paku encode sounds/ --output assets/
```

Paku preserves the directory structure. It accepts mono or stereo integer PCM WAVs at 16, 24 or 32 bits. Use `--force` to replace existing output files.

For other formats, pipe a WAV from FFmpeg without creating a temporary file.

```sh
ffmpeg -i music.flac -f wav -c:a pcm_s16le - | paku encode - -o music.paku
```

## How Paku works

**At build time**, the encoder tries different ways to predict the next sample. It spends more bits on blocks where the extra precision helps most. For stereo, it also tries encoding the center and the difference between channels. The search takes [more CPU time](performance.md#encoding-cost) than QOA or MP3.

**At playback**, the decoder follows the choices already stored in each [48-frame block](../conformance/format.md#block-decoding). Every voice shares the same compressed clip. To repeat part of a sound, save a copy of its playback cursor and restore it at the loop boundary.

Paku is open source and uses lossy compression. The [quality comparison](quality.md) shows where vocals and ringing instruments can lose detail.
