package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kefniark/paku/cmd/paku/wav"
)

// Preserve sample alignment and amplitude. Existing renders are never replaced.
func listen(dir, file, model string, f wav.Format, pcm []int16) error {
	if dir == "" {
		return nil
	}
	if f.Channels > 2 || uint64(len(pcm))*2+36 > 1<<32-1 {
		return fmt.Errorf("listening renders require mono/stereo PCM within RIFF size limits")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	base := filepath.Base(file)
	name := strings.TrimSuffix(base, filepath.Ext(base)) + "." + model + ".wav"
	w, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	var h [44]byte
	copy(h[:], "RIFF")
	size := uint32(len(pcm)) * 2
	le.PutUint32(h[4:], size+36)
	copy(h[8:], "WAVEfmt ")
	le.PutUint32(h[16:], 16)
	le.PutUint16(h[20:], 1)
	le.PutUint16(h[22:], uint16(f.Channels))
	le.PutUint32(h[24:], uint32(f.Rate))
	le.PutUint32(h[28:], uint32(f.Rate*f.Channels*2))
	le.PutUint16(h[32:], uint16(f.Channels*2))
	le.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	le.PutUint32(h[40:], size)
	if _, err = w.Write(h[:]); err == nil {
		err = binary.Write(w, le, pcm)
	}
	closeErr := w.Close()
	if err != nil {
		return err
	}
	return closeErr
}
