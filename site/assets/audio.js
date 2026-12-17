// Use the same Zig decoder for the waveform at build time and playback in the browser.
export async function decode(module, packet) {
  const { instance } = await WebAssembly.instantiate(module)
  const api = instance.exports
  const memory = api.memory
  const clip = Number(api.__heap_base)
  const voice = clip + 32
  const data = voice + 32
  const index = Math.ceil((data + packet.byteLength) / 4) * 4
  function reserve(end) {
    const extra = end - memory.buffer.byteLength
    if (extra > 0) memory.grow(Math.ceil(extra / 65536))
  }

  // The demo is mono. Sizes and offsets follow decoders/zig/paku.h on wasm32.
  reserve(index)
  new Uint8Array(memory.buffer, data, packet.byteLength).set(packet)
  const count = api.paku_index_len(data, packet.byteLength, 1)
  const out = index + count * 4
  reserve(out)
  if (!count || !api.paku_open(clip, data, packet.byteLength, 1, index, count)) {
    throw new Error('Invalid demo clip')
  }
  const [rate, frames] = new Uint32Array(memory.buffer, clip + 16, 2)
  reserve(out + frames * 2)
  if (!api.paku_at(clip, 0, voice) || api.paku_read(voice, out, frames) !== frames) {
    throw new Error('Incomplete demo clip')
  }
  return { rate, samples: new Int16Array(memory.buffer, out, frames) }
}
