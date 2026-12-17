#ifndef PAKU_H
#define PAKU_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct {
    const uint8_t *data;
    const uint32_t *offsets;
} paku_channel;

typedef struct {
    paku_channel streams[2];
    uint32_t rate, frames;
    uint8_t channels;
    bool mid_side;
} paku_clip;

typedef struct {
    uint32_t offset;
    int32_t older, newer;
} paku_cursor;

typedef struct {
    const paku_clip *clip;
    uint32_t position;
    paku_cursor cursors[2];
} paku_voice;

/* Pass valid, non-null pointers to distinct buffers. Input is a complete
   mono (1) or stereo (2) packet. Reserve this many uint32_t entries.
   Zero means an invalid header. Opening performs full validation. */
size_t paku_index_len(const uint8_t *data, size_t len, uint8_t channels);

/* Keep the clip, packet and index alive and immutable during playback.
   On failure discard the index contents. No library allocations. */
bool paku_open(paku_clip *clip, const uint8_t *data, size_t len,
               uint8_t channels, uint32_t *index, size_t index_len);

/* Frames run from zero through clip->frames. Copy a voice to save a loop
   point. Each voice can be advanced independently by one owner. */
bool paku_at(const paku_clip *clip, uint32_t frame, paku_voice *voice);

/* Capacity and return value count int16_t values. Stereo is interleaved.
   A trailing unpaired slot is left untouched. */
size_t paku_read(paku_voice *voice, int16_t *dst, size_t len);

#ifdef __cplusplus
}
#endif
#endif
