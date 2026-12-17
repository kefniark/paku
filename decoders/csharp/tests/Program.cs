using System;
using System.IO;
using System.Buffers.Binary;
using Paku;

static class Program
{
    static void Check(bool ok)
    {
        if (!ok) throw new Exception("Conformance check failed");
    }

    static void Invalid(ReadOnlyMemory<byte> packet, int channels)
    {
        try { Clip.Open(packet, channels); }
        catch (InvalidDataException) { return; }
        throw new Exception("Accepted corrupt packet");
    }

    static void Playback(Clip clip, short[] pcm)
    {
        Span<short> dst = stackalloc short[137];
        var v = clip.At(0);
        int written = 0;
        while (written < pcm.Length)
        {
            dst.Fill(123);
            int n = v.Read(dst);
            Check(n == Math.Min(pcm.Length - written, dst.Length / clip.Channels * clip.Channels));
            Check(dst.Slice(0, n).SequenceEqual(pcm.AsSpan(written, n)));
            Check(n == dst.Length || dst[n] == 123);
            written += n;
            Check(v.Position * clip.Channels == written);
        }
        Check(v.Read(dst) == 0);
        ReadOnlySpan<int> positions = stackalloc int[] { 0, 1, 47, 48, 49, 959, 960, 961, clip.Frames - 1, clip.Frames };
        foreach (int pos in positions)
        {
            if (pos > clip.Frames) continue;
            var cursor = clip.At(pos);
            var saved = cursor;
            Check(cursor.Read(dst.Slice(0, clip.Channels - 1)) == 0);
            int n = cursor.Read(dst);
            Check(n == Math.Min(pcm.Length - pos * clip.Channels, dst.Length / clip.Channels * clip.Channels));
            var expected = pcm.AsSpan(pos * clip.Channels, n);
            Check(dst.Slice(0, n).SequenceEqual(expected));
            dst.Clear();
            Check(saved.Read(dst) == n && dst.Slice(0, n).SequenceEqual(expected));
        }
    }

    static void Main(string[] args)
    {
        string root = args.Length == 0 ? "conformance/vectors" : args[0];
        foreach (string line in File.ReadLines(Path.Combine(root, "index.txt")))
        {
            var fields = line.Split(' ');
            string path = Path.Combine(root, fields[0]);
            int channels = int.Parse(fields[1]);
            var data = File.ReadAllBytes(path + ".paku");
            var clip = Clip.Open(data, channels);
            Check(clip.Channels == channels && clip.Rate == int.Parse(fields[2]) && clip.Frames == int.Parse(fields[3]));
            var bytes = File.ReadAllBytes(path + ".pcm");
            var pcm = new short[clip.Frames * channels];
            Check(bytes.Length == 2 * pcm.Length);
            for (int i = 0; i < pcm.Length; i++)
                pcm[i] = BinaryPrimitives.ReadInt16LittleEndian(bytes.AsSpan(2 * i));

            Playback(clip, pcm);
            long before = GC.GetAllocatedBytesForCurrentThread();
            Playback(clip, pcm);
            Check(GC.GetAllocatedBytesForCurrentThread() == before);
            foreach (int pos in new[] { -1, clip.Frames + 1 })
            {
                try { clip.At(pos); throw new Exception("Bad seek accepted"); }
                catch (ArgumentOutOfRangeException) { }
            }
            Invalid(data.AsMemory(0, data.Length - 1), channels);
            Invalid(data, 3 - channels);
            var corrupt = new byte[data.Length + 1];
            data.CopyTo(corrupt, 0);
            Invalid(corrupt, channels);
            int header = channels == 1 ? 0 : 4;
            foreach (int offset in new[] { header, header + 8, header + 12, header + 48, 0 })
            {
                data.CopyTo(corrupt, 0);
                corrupt.AsSpan(offset, 4).Clear();
                Invalid(corrupt.AsMemory(0, data.Length), channels);
            }
            if (channels == 2)
            {
                data.CopyTo(corrupt, 0);
                int right = 4 + (BinaryPrimitives.ReadInt32LittleEndian(data) & int.MaxValue);
                corrupt[right + 8] ^= 1;
                Invalid(corrupt.AsMemory(0, data.Length), channels);
            }
        }
        Console.WriteLine("C# conformance passed");
    }
}
