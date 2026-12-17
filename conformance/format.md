# Paku packet format

A Paku packet represents mono or stereo PCM16. The caller supplies the
channel count. All integers use little-endian byte order. A decoder must
reject incomplete packets, invalid dimensions or gains, and trailing data.

A mono packet consists of one channel stream. A stereo packet starts with
a 32-bit word followed by two complete channel streams. Bits 0–30 give
the first stream's byte length. Both streams must have the same sample
rate and frame count. With bit 31 clear they contain left and right.
With bit 31 set they contain mid and side. Reconstruct left as mid plus
side and right as mid minus side, saturating each result to PCM16.

## Channel stream

| Byte offset | Field |
|---:|---|
| 0 | ASCII `PAKU` followed by four zero bytes |
| 8 | Unsigned 32-bit sample rate in Hz, 1 through 16,777,215 |
| 12 | Unsigned 32-bit frame count, 1 through 2³⁰ |
| 16 | Eight predictor pairs of signed 16-bit coefficients, newest first |
| 48 | 31 unsigned 16-bit gains, each from 1 through 16,384. Gain zero is implicit |
| 110 | Restart groups, each covering up to 960 frames |

Every group begins with two signed PCM16 history samples, **oldest first**.
Each group contains up to 20 blocks of 48 frames. Only the final group or
block may be short. Even a partial block stores its entire payload.

## Block decoding

The first byte selects a predictor with its high three bits and a gain
with its low five bits. The gain index determines the code width.

| Gain index | Bits per code | Payload bytes after the tag |
|---|---:|---:|
| 0–8 | 1 | 6 |
| 9–20 | 2 | 12 |
| 21–31 | 3 | 18 |

Read codes from the payload least significant bit first, including across
byte boundaries. Decode only the declared number of frames.

1. Multiply the newer and older history samples by the first and second
   predictor coefficients, respectively. Add the products with signed
   32-bit wraparound, then shift right arithmetically by 13.
2. For code `c`, take element `c >> 1` of `[3, 11, 19, 28]`. Multiply by
   the gain, add two and shift right by two. Negate if `c` is odd.
3. Add the result to the prediction and clamp to −32768 through 32767.
   Shift the reconstructed sample into the history. Replace both history
   samples at the next restart.

## Conformance

Each line of [index.txt](vectors/index.txt) lists the base name, channels,
rate and frames. Compare decoded samples to the corresponding `.pcm` file,
which contains little-endian signed PCM16, interleaved left first for stereo.
Positions count frames. Reads count PCM16 values and leave an unmatched
stereo output slot untouched. Seeking to the end is valid.

From the repository root, `go test ./conformance` checks the fixtures
against the Go decoder. To regenerate them after an intentional format
change, run `go test ./conformance -update`.
