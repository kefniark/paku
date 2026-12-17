#include "paku.h"
#ifdef NDEBUG
#undef NDEBUG
#endif
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static uint8_t *load(const char *root, const char *name, const char *suffix, size_t *len) {
    char path[1024];
    int n = snprintf(path, sizeof path, "%s/%s.%s", root, name, suffix);
    assert(n > 0 && (size_t)n < sizeof path);
    FILE *f = fopen(path, "rb");
    assert(f);
    assert(!fseek(f, 0, SEEK_END));
    long size = ftell(f);
    assert(size > 0);
    rewind(f);
    *len = (size_t)size;
    uint8_t *bytes = malloc(*len + 1);
    assert(bytes && fread(bytes, 1, *len, f) == *len);
    bytes[*len] = 0;
    fclose(f);
    return bytes;
}

static void read_chunk(paku_voice *voice, const uint8_t *pcm, uint32_t frame) {
    const paku_clip *c = voice->clip;
    int16_t out[137];
    out[136] = 123;
    size_t remaining = (size_t)(c->frames - frame) * c->channels;
    size_t capacity = 137 / c->channels * c->channels;
    size_t count = paku_read(voice, out, 137);
    assert(count == (remaining < capacity ? remaining : capacity));
    assert(voice->position == frame + count / c->channels);
    if (c->channels == 2) assert(out[136] == 123);
    pcm += (size_t)frame * c->channels * 2;
    for (size_t i = 0; i < count; ++i)
        assert((uint16_t)out[i] == (pcm[2*i] | pcm[2*i+1] << 8));
}

static void check(const char *root, const char *name, uint8_t channels, uint32_t rate, uint32_t frames) {
    size_t len, size;
    uint8_t *data = load(root, name, "paku", &len);
    uint8_t *pcm = load(root, name, "pcm", &size);
    assert(size == (size_t)frames * channels * 2);
    size_t n = paku_index_len(data, len, channels);
    assert(n == (frames + 959) / 960 * channels);
    uint32_t *index = malloc(n * sizeof *index);
    assert(index);
    paku_clip clip;
    assert(!paku_open(&clip, data, len, channels, index, n - 1));
    assert(!paku_open(&clip, data, len, 3 - channels, index, n));
    assert(!paku_open(&clip, data, len + 1, channels, index, n));
    assert(!paku_open(&clip, data, len - 1, channels, index, n));
    size_t header = channels == 1 ? 0 : 4;
    const size_t offsets[] = {0, header, header + 8, header + 12, header + 48};
    for (size_t i = 0; i < sizeof offsets / sizeof *offsets; ++i) {
        uint8_t saved[4];
        memcpy(saved, data + offsets[i], 4);
        memset(data + offsets[i], 0, 4);
        assert(!paku_open(&clip, data, len, channels, index, n));
        memcpy(data + offsets[i], saved, 4);
    }
    assert(paku_open(&clip, data, len, channels, index, n));
    assert(clip.channels == channels && clip.frames == frames && clip.rate == rate);
    paku_voice v;
    assert(!paku_at(&clip, frames + 1, &v));
    assert(paku_at(&clip, 0, &v));
    while (v.position < frames) read_chunk(&v, pcm, v.position);
    const uint32_t seeks[] = {0, 1, 47, 48, 49, 959, 960, 961, frames - 1, frames};
    for (size_t i = 0; i < sizeof seeks / sizeof *seeks; ++i) {
        if (seeks[i] > frames) continue;
        assert(paku_at(&clip, seeks[i], &v));
        paku_voice saved = v;
        int16_t untouched = 123;
        assert(paku_read(&v, &untouched, channels - 1) == 0 && untouched == 123);
        read_chunk(&v, pcm, seeks[i]);
        read_chunk(&saved, pcm, seeks[i]);
    }
    free(index);
    free(pcm);
    free(data);
}

int main(int argc, char **argv) {
    const char *root = argc > 1 ? argv[1] : "../../conformance/vectors";
    size_t len;
    char *text = (char *)load(root, "index", "txt", &len);
    char name[128];
    unsigned channels, rate, frames;
    int used, files = 0;
    const char *p = text;
    while (sscanf(p, "%127s%u%u%u%n", name, &channels, &rate, &frames, &used) == 4) {
        check(root, name, (uint8_t)channels, rate, frames);
        p += used;
        files++;
    }
    assert(files && !p[strspn(p, " \r\n\t")]);
    free(text);
    printf("C ABI conformance passed (%d files)\n", files);
    return 0;
}
