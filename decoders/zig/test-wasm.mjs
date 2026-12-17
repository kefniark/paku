// Run from decoders/zig after "zig build wasm". All pointers are wasm32 offsets.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const root = process.argv[2] ?? "../../conformance/vectors";
const { instance } = await WebAssembly.instantiate(readFileSync("zig-out/bin/paku.wasm"));
const api = instance.exports;
const clip = Number(api.__heap_base);
const voice = clip + 32; // wasm32 paku_clip occupies 28 bytes, rounded up here.
const index = voice + 32;
const lines = readFileSync(root + "/index.txt", "utf8").trim().split("\n");

for (const line of lines) {
    const [name, channels, , frames] = line.split(" ");
    const packet = readFileSync(root + "/" + name + ".paku");
    const pcm = readFileSync(root + "/" + name + ".pcm");
    const entries = Math.ceil(frames / 960) * channels;
    const data = index + 4 * entries;
    const out = data + packet.length + packet.length % 2;
    const extra = out + pcm.length - api.memory.buffer.byteLength;
    if (extra > 0) api.memory.grow(Math.ceil(extra / 65536));
    const memory = Buffer.from(api.memory.buffer);
    packet.copy(memory, data);
    assert.equal(api.paku_index_len(data, packet.length, channels), entries);
    assert.equal(api.paku_open(clip, data, packet.length, channels, index, entries), 1);
    for (const frame of [0, 1, 47, 959, 960, 961, Number(frames)]) {
        if (frame > frames) continue;
        assert.equal(api.paku_at(clip, frame, voice), 1);
        const count = api.paku_read(voice, out, frames * channels);
        assert.equal(count, (frames - frame) * channels);
        assert.deepEqual(memory.subarray(out, out + 2 * count), pcm.subarray(2 * frame * channels));
    }
}
console.log("WebAssembly conformance passed (%d files)", lines.length);
