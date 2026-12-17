// C ABI shared by the static library and freestanding WebAssembly module.
const paku = @import("paku.zig");

export fn paku_index_len(data: [*]const u8, len: usize, channels: u8) usize {
    return paku.Clip.indexLen(data[0..len], channels) catch 0;
}

export fn paku_open(clip: *paku.Clip, data: [*]const u8, len: usize, channels: u8, index: [*]u32, index_len: usize) bool {
    clip.* = paku.Clip.open(data[0..len], channels, index[0..index_len]) catch return false;
    return true;
}

export fn paku_at(clip: *const paku.Clip, frame: u32, voice: *paku.Voice) bool {
    voice.* = clip.at(frame) catch return false;
    return true;
}

export fn paku_read(voice: *paku.Voice, dst: [*]i16, len: usize) usize {
    return voice.read(dst[0..len]);
}
