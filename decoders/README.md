# Paku playback

Use the [Paku CLI](../site/index.md#quick-start) to encode assets. All decoders
read the same [Paku packets](../conformance/format.md). Keep the compressed
data immutable and share one clip across voices.

Supply the channel count from the asset metadata. Seeking counts frames.
Reading returns the number of signed 16-bit values written, interleaved
left then right for stereo. Zero means the clip ended or the buffer
cannot hold a complete frame.

## Go

Import [github.com/kefniark/paku](../decode.go). Use `paku.Open` for mono
or `paku.OpenStereo` for interleaved stereo output. Both validate the
packet and build a seek index once. The example reads from a stereo clip
and restores the voice to its starting position.

```go
clip, err := paku.OpenStereo(packet)
if err != nil {
    return err
}
voice, err := clip.At(0)
if err != nil {
    return err
}
loop := voice
written := voice.Read(output)
voice = loop
```

Keep the packet alive and unchanged for as long as any voice uses it.
The value of `written` counts samples across both channels.

## C#

Copy [Paku.cs](csharp/Paku.cs) into a Unity or .NET project, or reference
[Paku.csproj](csharp/Paku.csproj). The library targets .NET Standard 2.1
and C# 9. It uses no native plugins or external packages.

```csharp
var clip = Paku.Clip.Open(packet, channels: 2);
var voice = clip.At(0);
var loop = voice;
int written = voice.Read(output);
voice = loop;
```

Pass a `byte[]` or `ReadOnlyMemory<byte>` for the packet and a `short[]`
or `Span<short>` for output. Open the clip before playback. Each voice
is a mutable value type, so store it in a variable or field and use
`ref` when a helper needs to advance it.

## Zig

Copy [paku.zig](zig/paku.zig) into your source tree. Reserve one `u32`
per 960 frames per channel. The clip borrows the packet and index.
Keep both alive and keep the clip at a stable address while voices exist.

```zig
const paku = @import("paku.zig");
const index = try allocator.alloc(u32, try paku.Clip.indexLen(packet, 2));
defer allocator.free(index);
const clip = try paku.Clip.open(packet, 2, index);
var voice = try clip.at(0);
const loop = voice;
const written = voice.read(output);
voice = loop;
```

## C and C++

Download [`paku-c.zip` from GitHub Releases](https://github.com/kefniark/paku/releases).
Add `include/` to your header search path and include [paku.h](zig/paku.h).
Link the static library for your target from `lib/`. The ZIP includes x64
and ARM64 builds for Linux, macOS and Windows. No Zig installation is required.

| Target | Example from the extracted folder |
|---|---|
| Linux x64 | `cc game.c -Iinclude lib/linux-x64/libpaku.a -o game` |
| macOS Apple silicon | `c++ game.cpp -Iinclude lib/macos-arm64/libpaku.a -o game` |
| Windows x64 (MSVC) | `cl /Iinclude game.cpp lib\windows-x64\paku.lib` |

Use `paku_index_len` to size the index, then `paku_open`, `paku_at`
and `paku_read`. The caller owns all memory. See [test.c](zig/test.c)
for a complete example.

## WebAssembly

Download `paku.wasm` and its accompanying `paku.wasm.LICENSE.txt` from [GitHub Releases](https://github.com/kefniark/paku/releases). Keep the notice with the module when you redistribute it.
The freestanding module exports its memory,
`__heap_base` and the four C functions. Pass offsets into that memory
for pointers. [The Node test](zig/test-wasm.mjs) shows how to lay out
the clip, voice, index, packet and PCM buffer. The [homepage player](../site/assets/audio.js)
uses this decoder to play a mono Paku file in the browser.

## Development

From the repository root, install the [pinned tools](../mise.toml) with
mise. Zig supplies the C compiler. Node runs the WebAssembly tests.
The .NET 10 SDK builds the library for .NET Standard 2.1.

```sh
mise install
mise run check
```

Run `mise run build`, `mise run lint` or `mise run test` for a single
stage. Add a suffix to work on one implementation.

| Implementation | Build | Lint | Test |
|---|---|---|---|
| Go CLI, library and benchmarks | `build:go` | `lint:go` | `test:go`, `test:simd` |
| Zig and C | `build:zig` | `lint:zig` | `test:zig` |
| WebAssembly | `build:wasm` | `lint:wasm` | `test:wasm` |
| C# | `build:csharp` | `lint:csharp` | `test:csharp` |

For example, `mise run test:wasm` builds the module and checks it
against the [shared vectors](../conformance/vectors) in Node.

Run `mise run release` to build the download packages and `SHA256SUMS`
locally in `dist/`. Publishing a GitHub release runs the same build and
attaches the downloads. Running the **Release artifacts** workflow manually
creates a preview in GitHub Actions.
