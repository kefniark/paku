// Paku decoder. Copy this file into a C# 9 / .NET Standard 2.1 project.
#nullable enable
using System;
using System.Buffers.Binary;
using System.IO;

namespace Paku
{
    /// <summary>A validated packet and seek index shared by any number of voices.</summary>
    /// <remarks>Opening allocates the tables and index. Seeking and reading reuse them.</remarks>
    public sealed class Clip
    {
        private const int BlockFrames = 48, GroupFrames = 960;
        private const int PredictorsOffset = 16, GainsOffset = 48, HeaderBytes = 110;
        private const ulong Signature = 0x00000000554B4150UL; // "PAKU" followed by four zero bytes

        private readonly Channel first;
        private readonly Channel? second;
        private readonly bool midSide;

        /// <summary>Sample rate in Hz.</summary>
        public int Rate => first.Rate;
        /// <summary>Length in frames. Each frame contains one sample per channel.</summary>
        public int Frames => first.Frames;
        public int Channels => second == null ? 1 : 2;

        /// <summary>Open a complete mono (1) or stereo (2) packet before playback.</summary>
        /// <remarks>Supply the channel count from the asset metadata. Keep the packet
        /// bytes unchanged while the clip or any of its voices are in use.</remarks>
        public static Clip Open(ReadOnlyMemory<byte> packet, int channels)
        {
            if (channels == 1) return new Clip(new Channel(packet), null, false);
            if (channels != 2) throw new ArgumentOutOfRangeException(nameof(channels));
            if (packet.Length < 4) throw InvalidPacket();

            // Stereo stores two channel streams. The prefix gives the first
            // stream's byte length and uses the top bit to signal mid/side.
            uint prefix = BinaryPrimitives.ReadUInt32LittleEndian(packet.Span);
            int firstLength = (int)(prefix & 0x7fffffff);
            packet = packet.Slice(4);
            if (firstLength > packet.Length) throw InvalidPacket();

            var first = new Channel(packet.Slice(0, firstLength));
            var second = new Channel(packet.Slice(firstLength));
            if (first.Frames != second.Frames || first.Rate != second.Rate) throw InvalidPacket();
            return new Clip(first, second, (prefix >> 31) != 0);
        }

        private Clip(Channel first, Channel? second, bool midSide)
        {
            this.first = first;
            this.second = second;
            this.midSide = midSide;
        }

        /// <summary>Start a voice at any frame from zero through the end of the clip.</summary>
        public Voice At(int frame) => new Voice(this, frame);

        /// <summary>A mutable playback cursor. Copy it to save a loop point.</summary>
        public struct Voice
        {
            private readonly Clip clip;
            private Cursor firstCursor, secondCursor;

            /// <summary>The next frame to read.</summary>
            public int Position { get; private set; }

            internal Voice(Clip clip, int frame)
            {
                if (frame < 0 || frame > clip.Frames) throw new ArgumentOutOfRangeException(nameof(frame));
                this.clip = clip;
                Position = frame;
                firstCursor = secondCursor = default;
                if (frame == clip.Frames) return;

                // Each group starts with fresh predictor history. Replay only
                // the frames between that restart and the requested position.
                int group = frame / GroupFrames;
                int skip = frame % GroupFrames;
                firstCursor = new Cursor(clip.first.GroupOffsets[group]);
                if (clip.second != null) secondCursor = new Cursor(clip.second.GroupOffsets[group]);
                if (skip == 0) return;

                Span<short> discard = stackalloc short[GroupFrames];
                firstCursor.Decode(clip.first, frame - skip, skip, discard, 1);
                if (clip.second != null) secondCursor.Decode(clip.second, frame - skip, skip, discard, 1);
            }

            /// <summary>Write whole frames and return the number of PCM16 values written.</summary>
            /// <remarks>Stereo alternates left and right. An unpaired final slot stays untouched.</remarks>
            public int Read(Span<short> dst)
            {
                int stride = clip.Channels;
                int frames = Math.Min(dst.Length / stride, clip.Frames - Position);
                if (frames == 0) return 0;

                firstCursor.Decode(clip.first, Position, frames, dst, stride);
                if (clip.second != null)
                {
                    secondCursor.Decode(clip.second, Position, frames, dst.Slice(1), 2);
                    if (clip.midSide)
                    {
                        for (int i = 0; i < 2 * frames; i += 2)
                        {
                            int mid = dst[i], side = dst[i + 1];
                            dst[i] = Clamp(mid + side);
                            dst[i + 1] = Clamp(mid - side);
                        }
                    }
                }
                Position += frames;
                return frames * stride;
            }
        }

        private static InvalidDataException InvalidPacket() => new InvalidDataException("Invalid Paku packet");
        private static short ReadInt16(ReadOnlySpan<byte> data, int offset) =>
            BinaryPrimitives.ReadInt16LittleEndian(data.Slice(offset));
        private static short Clamp(int sample) => (short)Math.Min(short.MaxValue, Math.Max(short.MinValue, sample));

        // The gain index selects the code width. Even the last partial block
        // stores a tag byte and all 48 codes.
        private static int CodeWidth(int gainIndex) => gainIndex < 9 ? 1 : gainIndex < 21 ? 2 : 3;
        private static int BlockBytes(int width) => 1 + (BlockFrames / 8) * width;

        private sealed class Channel
        {
            public readonly ReadOnlyMemory<byte> Data;
            public readonly int Rate, Frames;
            public readonly int[] GroupOffsets;
            public readonly int[] Residuals = new int[32 * 8];

            public Channel(ReadOnlyMemory<byte> packet)
            {
                Data = packet;
                var data = packet.Span;
                if (data.Length < HeaderBytes || BinaryPrimitives.ReadUInt64LittleEndian(data) != Signature)
                    throw InvalidPacket();

                Rate = BinaryPrimitives.ReadInt32LittleEndian(data.Slice(8));
                Frames = BinaryPrimitives.ReadInt32LittleEndian(data.Slice(12));
                if (Rate < 1 || Rate > 0xffffff || Frames < 1 || Frames > 1 << 30)
                    throw InvalidPacket();
                int blocks = (Frames + BlockFrames - 1) / BlockFrames;
                if (data.Length < HeaderBytes + BlockBytes(1) * blocks) throw InvalidPacket();

                // Precompute eight signed corrections per gain. Gain zero
                // leaves the prediction unchanged. Odd codes subtract.
                ReadOnlySpan<int> steps = stackalloc int[] { 3, 11, 19, 28 };
                for (int gainIndex = 1; gainIndex < 32; gainIndex++)
                {
                    int gain = ReadInt16(data, GainsOffset + 2 * (gainIndex - 1));
                    if (gain < 1 || gain > 16384) throw InvalidPacket();
                    for (int step = 0; step < steps.Length; step++)
                    {
                        int magnitude = (gain * steps[step] + 2) >> 2;
                        int index = 8 * gainIndex + 2 * step;
                        Residuals[index] = magnitude;
                        Residuals[index + 1] = -magnitude;
                    }
                }

                // Scan the tags once to validate the stream and index each restart.
                GroupOffsets = new int[(Frames + GroupFrames - 1) / GroupFrames];
                int offset = HeaderBytes;
                for (int frame = 0; frame < Frames; frame += BlockFrames)
                {
                    if (frame % GroupFrames == 0)
                    {
                        GroupOffsets[frame / GroupFrames] = offset;
                        offset += 4; // Two PCM16 history samples.
                    }
                    if (offset >= data.Length) throw InvalidPacket();
                    offset += BlockBytes(CodeWidth(data[offset] & 31));
                }
                if (offset != data.Length) throw InvalidPacket();
            }
        }

        // One channel's byte position and two most recent reconstructed samples.
        private struct Cursor
        {
            private int offset, older, newer;

            public Cursor(int offset)
            {
                this.offset = offset;
                older = newer = 0;
            }

            public void Decode(Channel channel, int frame, int count, Span<short> dst, int stride)
            {
                var data = channel.Data.Span;
                int end = frame + count, output = 0;
                while (frame < end)
                {
                    if (frame % GroupFrames == 0)
                    {
                        older = ReadInt16(data, offset);
                        newer = ReadInt16(data, offset + 2);
                        offset += 4;
                    }

                    // High three tag bits select the predictor, low five select the gain.
                    int tag = data[offset];
                    int pair = PredictorsOffset + (tag >> 5) * 4;
                    int newerWeight = ReadInt16(data, pair), olderWeight = ReadInt16(data, pair + 2);
                    int gainIndex = tag & 31;
                    int width = CodeWidth(gainIndex);
                    int mask = (1 << width) - 1;

                    // A read may resume or stop partway through this block.
                    int inBlock = frame % BlockFrames;
                    int toRead = Math.Min(end - frame, BlockFrames - inBlock);
                    int lastBit = (inBlock + 1) * width - 1;
                    for (int i = 0; i < toRead; i++, lastBit += width)
                    {
                        // Read the byte containing the code's last bit and its
                        // predecessor (initially the tag). This stays inside the block.
                        int word = BinaryPrimitives.ReadUInt16LittleEndian(data.Slice(offset + lastBit / 8));
                        int shift = 8 + lastBit % 8 + 1 - width;
                        int code = (word >> shift) & mask;

                        // Paku wraps the 32-bit sum before shifting out 13 fractional bits.
                        int prediction = unchecked(newer * newerWeight + older * olderWeight) >> 13;
                        short sample = Clamp(prediction + channel.Residuals[8 * gainIndex + code]);
                        older = newer;
                        newer = sample;
                        dst[output] = sample;
                        output += stride;
                    }
                    frame += toRead;
                    if (inBlock + toRead == BlockFrames) offset += BlockBytes(width);
                }
            }
        }
    }
}
