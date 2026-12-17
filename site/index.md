# A tiny audio codec for **games.**

Paku builds on [Quite OK Audio](https://qoaformat.org/) (QOA) to shrink your sound bank. Encode once at build time, then play, seek and loop sounds without allocating memory.

[Get started](#quick-start) [View benchmark](benchmark.md)

---

- [**30% smaller** than QOA across 122 clips](benchmark.md)
- [**1.9% CPU** on one core with 128 voices](performance.md)
- [**Zero allocations** during playback and seeking](../decoders/README.md)

---

## Quick start

Clone [Paku on GitHub](https://github.com/kefniark/paku) and run the CLI from the repository root with Go 1.27 or later. The encoder picks the settings for each sound automatically.

### Encode one sound

```sh
go run ./cmd/paku encode effect.wav
```

This creates `effect.paku` next to the WAV. Store the channel count alongside the packet so your [decoder](../decoders/README.md) knows how to open it.

### Encode a sound bank

```sh
go run ./cmd/paku encode sounds/ --output assets/
```

Paku preserves the directory structure. It accepts mono or stereo integer PCM WAVs at 16, 24 or 32 bits. Use `--force` to replace existing output files.

For other formats, pipe a WAV from FFmpeg without creating a temporary file.

```sh
ffmpeg -i music.flac -f wav -c:a pcm_s16le - | go run ./cmd/paku encode - -o music.paku
```

## How Paku works

**At build time**, the encoder tries different ways to predict the next sample. It spends more bits on blocks where the extra precision helps most. For stereo, it also tries encoding the center and the difference between channels. The search takes [more CPU time](performance.md#encoding-cost) than QOA or MP3.

**At playback**, the decoder follows the choices already stored in each [48-frame block](../conformance/format.md#block-decoding). Every voice shares the same compressed clip. To repeat part of a sound, save a copy of its playback cursor and restore it at the loop boundary.

Paku is open source and uses lossy compression. The [quality comparison](quality.md) shows where vocals and ringing instruments can lose detail.
