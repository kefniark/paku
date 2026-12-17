package suite

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/kefniark/paku"
	"github.com/kefniark/paku/bench/internal/mp3"
	"github.com/kefniark/paku/bench/internal/qoa"
	"github.com/kefniark/paku/bench/internal/sea"
)

// Every adapter writes interleaved PCM16 values, up to the requested whole
// frame count. A short read is allowed only at the exact end.
type decoder interface{ Read([]int16) (int, error) }

type packet struct {
	info   Source
	codec  string
	data   []byte
	mono   *paku.Clip
	stereo *paku.StereoClip
	qoa    *qoa.Decoder
	sea    *sea.Decoder
}

func (p *packet) admit() error {
	var err error
	s := p.info
	switch p.codec {
	case QOA, Search:
		p.qoa, err = qoa.NewDecoder(p.data, s.Rate, s.Channels, s.Frames)
	case SEA:
		p.sea, err = sea.NewDecoder(p.data, s.Rate, s.Channels, s.Frames)
	case Paku:
		return p.admitPaku()
	}
	return err
}

func (p *packet) admitPaku() error {
	var c interface {
		Rate() int
		Samples() int
	}
	var err error
	if p.info.Channels == 2 {
		p.stereo, err = paku.OpenStereo(p.data)
		c = p.stereo
	} else {
		p.mono, err = paku.Open(p.data)
		c = p.mono
	}
	if err != nil {
		return err
	}
	if c.Samples() != p.info.Frames || c.Rate() != p.info.Rate {
		return errors.New("incorrect Paku sample count or rate")
	}
	return nil
}

func (p *packet) voice() (decoder, error) {
	switch p.codec {
	case PCM:
		return &raw{p.data, p.info.Channels}, nil
	case QOA, Search:
		v := *p.qoa
		return &v, nil
	case SEA:
		v := *p.sea
		return &v, nil
	case MP3:
		return mp3.NewDecoder(p.data, p.info.Rate, p.info.Channels, p.info.Frames)
	case Paku:
		return p.pakuVoice()
	}
	return nil, fmt.Errorf("unknown codec %s", p.codec)
}

func (p *packet) pakuVoice() (decoder, error) {
	if p.info.Channels == 2 {
		v, err := p.stereo.At(0)
		return &stereo{v}, err
	}
	v, err := p.mono.At(0)
	return &mono{v}, err
}

type raw struct {
	data     []byte
	channels int
}

func (d *raw) Read(dst []int16) (int, error) {
	if len(d.data) == 0 {
		return 0, io.EOF
	}
	if len(dst)%d.channels != 0 {
		return 0, io.ErrShortBuffer
	}
	n := min(len(d.data)/2, len(dst))
	unpackPCM(dst[:n], d.data)
	d.data = d.data[n*2:]
	return n, nil
}

func unpackPCM(dst []int16, src []byte) {
	for i := range dst {
		dst[i] = int16(binary.LittleEndian.Uint16(src[2*i:]))
	}
}

type mono struct{ v paku.Voice }

func (m *mono) Read(out []int16) (int, error) {
	n := m.v.Read(out)
	if n == 0 {
		return 0, io.EOF
	}
	return n, nil
}

type stereo struct{ v paku.StereoVoice }

func (s *stereo) Read(out []int16) (int, error) {
	if len(out)%2 != 0 {
		return 0, io.ErrShortBuffer
	}
	n := s.v.Read(out)
	if n == 0 {
		return 0, io.EOF
	}
	return n, nil
}
