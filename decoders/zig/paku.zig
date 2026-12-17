//! Paku decoder. Open a clip once and share it across playback voices.
//! The caller owns all memory. Keep the clip at a stable address while playing.
const std = @import("std");

const block_frames = 48;
const group_frames = 960;
const predictors_offset = 16;
const gains_offset = 48;
const header_bytes = 110;
const steps = [_]i32{ 3, 11, 19, 28 };
const Invalid = error{InvalidPacket};

/// A validated packet and seek index. The extern layouts match paku.h.
pub const Clip = extern struct {
    streams: [2]Channel,
    rate: u32,
    frames: u32,
    channels: u8,
    mid_side: bool,

    /// Reserve one u32 per restart group per channel. Supply the channel
    /// count (1 or 2) from the asset metadata. Only headers are checked here.
    pub fn indexLen(data: []const u8, channels: u8) Invalid!usize {
        const packet = try Packet.parse(data, channels);
        return packet.groupCount() * channels;
    }

    /// Validate the complete packet and fill the caller's index. Keep both
    /// buffers alive and unchanged while the clip or any voice is in use.
    pub fn open(data: []const u8, channels: u8, index: []u32) !Clip {
        const packet = try Packet.parse(data, channels);
        const groups = packet.groupCount();
        if (index.len < groups * channels) return error.IndexTooSmall;

        const first = try Channel.open(packet.streams[0], packet.frames, index[0..groups]);
        const second = if (channels == 2)
            try Channel.open(packet.streams[1], packet.frames, index[groups..][0..groups])
        else
            first; // Only streams[0] is read for mono.
        return .{
            .streams = .{ first, second },
            .rate = packet.rate,
            .frames = packet.frames,
            .channels = channels,
            .mid_side = packet.mid_side,
        };
    }

    /// Start a voice at any frame from zero through the end of the clip.
    pub fn at(self: *const Clip, frame: u32) !Voice {
        if (frame > self.frames) return error.OutOfRange;
        var voice = Voice{ .clip = self, .position = frame };
        if (frame == self.frames) return voice;

        // Each group starts with fresh predictor history. Replay only
        // the frames between that restart and the requested position.
        const group = frame / group_frames;
        const skip = frame % group_frames;
        var discard: [group_frames]i16 = undefined;
        for (0..self.channels) |i| {
            const channel = self.streams[i];
            const cursor = &voice.cursors[i];
            cursor.offset = channel.offsets[group];
            if (skip != 0) cursor.decode(channel, frame - skip, skip, &discard, 1);
        }
        return voice;
    }
};

/// A mutable playback cursor. Copy it to save a loop point.
pub const Voice = extern struct {
    clip: *const Clip,
    position: u32, // Next frame to read.
    cursors: [2]Cursor = .{ .{}, .{} },

    /// Write whole frames and return the number of PCM16 values written.
    /// Stereo alternates left and right. An unpaired final slot stays untouched.
    pub fn read(self: *Voice, dst: []i16) usize {
        const clip = self.clip;
        const frames = @min(dst.len / clip.channels, clip.frames - self.position);
        if (frames == 0) return 0;

        for (0..clip.channels) |i| {
            self.cursors[i].decode(clip.streams[i], self.position, frames, dst[i..], clip.channels);
        }
        if (clip.mid_side) {
            for (0..frames) |i| {
                const mid: i32 = dst[2 * i];
                const side: i32 = dst[2 * i + 1];
                dst[2 * i] = clamp(mid + side);
                dst[2 * i + 1] = clamp(mid - side);
            }
        }
        self.position += @intCast(frames);
        return frames * clip.channels;
    }
};

fn readU32(data: []const u8) u32 {
    return std.mem.readInt(u32, data[0..4], .little);
}

fn readI16(data: [*]const u8) i32 {
    return std.mem.readInt(i16, data[0..2], .little);
}

fn clamp(sample: i32) i16 {
    return @intCast(@max(-32768, @min(32767, sample)));
}

// The gain index selects the code width. Even the last partial block
// stores a tag byte and all 48 codes.
fn codeWidth(gain_index: usize) usize {
    return if (gain_index < 9) 1 else if (gain_index < 21) 2 else 3;
}

fn blockBytes(width: usize) usize {
    return 1 + (block_frames / 8) * width;
}

// Keep the stream lengths until opening has validated every block.
const Packet = struct {
    streams: [2][]const u8,
    frames: u32,
    rate: u32,
    mid_side: bool,

    fn parse(data: []const u8, channels: u8) Invalid!Packet {
        var streams = [2][]const u8{ data, &.{} };
        var mid_side = false;
        switch (channels) {
            1 => {},
            2 => {
                // The prefix gives the first stream's byte length and
                // uses the top bit to signal mid/side.
                if (data.len < 4) return error.InvalidPacket;
                const prefix = readU32(data);
                const first_len = prefix & 0x7fffffff;
                if (first_len > data.len - 4) return error.InvalidPacket;
                streams = .{ data[4..][0..first_len], data[4 + first_len ..] };
                mid_side = prefix >> 31 != 0;
            },
            else => return error.InvalidPacket,
        }

        const signature = "PAKU\x00\x00\x00\x00";
        for (streams[0..channels]) |stream| {
            if (stream.len < header_bytes or !std.mem.eql(u8, stream[0..8], signature))
                return error.InvalidPacket;
        }

        const rate = readU32(streams[0][8..]);
        const frames = readU32(streams[0][12..]);
        if (rate == 0 or rate > 0xffffff or frames == 0 or frames > 1 << 30)
            return error.InvalidPacket;
        for (streams[0..channels]) |stream| {
            const blocks = (frames + block_frames - 1) / block_frames;
            if (readU32(stream[8..]) != rate or readU32(stream[12..]) != frames or
                stream.len < header_bytes + blockBytes(1) * blocks)
                return error.InvalidPacket;
        }
        return .{ .streams = streams, .frames = frames, .rate = rate, .mid_side = mid_side };
    }

    fn groupCount(self: Packet) usize {
        return (self.frames + group_frames - 1) / group_frames;
    }
};

const Channel = extern struct {
    data: [*]const u8,
    offsets: [*]const u32,

    fn open(data: []const u8, frames: u32, offsets: []u32) Invalid!Channel {
        // Gain zero is implicit. The header stores only gains 1 through 31.
        for (0..31) |i| {
            const gain = readI16(data.ptr + gains_offset + 2 * i);
            if (gain < 1 or gain > 16384) return error.InvalidPacket;
        }

        // Scan the tags once to validate the stream and index each restart.
        var offset: usize = header_bytes;
        var frame: usize = 0;
        while (frame < frames) : (frame += block_frames) {
            if (frame % group_frames == 0) {
                offsets[frame / group_frames] = @intCast(offset);
                offset += 4; // Two PCM16 history samples.
            }
            if (offset >= data.len) return error.InvalidPacket;
            offset += blockBytes(codeWidth(data[offset] & 31));
        }
        if (offset != data.len) return error.InvalidPacket;
        return .{ .data = data.ptr, .offsets = offsets.ptr };
    }
};

// One channel's byte position and two most recent reconstructed samples.
const Cursor = extern struct {
    offset: u32 = 0,
    older: i32 = 0,
    newer: i32 = 0,

    fn decode(self: *Cursor, channel: Channel, start: usize, count: usize, dst: []i16, stride: usize) void {
        var frame = start;
        const end = start + count;
        var output: usize = 0;
        while (frame < end) {
            if (frame % group_frames == 0) {
                self.older = readI16(channel.data + self.offset);
                self.newer = readI16(channel.data + self.offset + 2);
                self.offset += 4;
            }

            // High three tag bits select the predictor, low five select the gain.
            const block = channel.data + self.offset;
            const tag = block[0];
            const pair = channel.data + predictors_offset + @as(usize, tag >> 5) * 4;
            const newer_weight = readI16(pair);
            const older_weight = readI16(pair + 2);
            const gain_index: usize = tag & 31;
            const gain = if (gain_index == 0) 0 else readI16(channel.data + gains_offset + (gain_index - 1) * 2);
            const width = codeWidth(gain_index);
            const mask = (@as(u16, 1) << @intCast(width)) - 1;

            // A read may resume or stop partway through this block.
            const in_block = frame % block_frames;
            const to_read = @min(end - frame, block_frames - in_block);
            var last_bit = (in_block + 1) * width - 1;
            for (0..to_read) |_| {
                // Read the byte containing the code's last bit and its
                // predecessor (initially the tag). This stays inside the block.
                const word = std.mem.readInt(u16, block[last_bit / 8 ..][0..2], .little);
                const shift: u4 = @intCast(8 + last_bit % 8 + 1 - width);
                const code = (word >> shift) & mask;
                const magnitude = (gain * steps[code >> 1] + 2) >> 2;
                const residual = if (code & 1 == 0) magnitude else -magnitude;

                // Paku wraps the 32-bit sum before shifting out 13 fractional bits.
                const prediction = (self.newer * newer_weight +% self.older * older_weight) >> 13;
                const sample = clamp(prediction + residual);
                self.older = self.newer;
                self.newer = sample;
                dst[output] = sample;
                output += stride;
                last_bit += width;
            }
            frame += to_read;
            if (in_block + to_read == block_frames) self.offset += @intCast(blockBytes(width));
        }
    }
};
