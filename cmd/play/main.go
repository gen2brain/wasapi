//go:build windows

package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"time"

	"github.com/gen2brain/wasapi"
)

func main() {
	var (
		device    string
		tone      float64
		seconds   float64
		buffer    time.Duration
		exclusive bool
	)

	flag.StringVar(&device, "device", "", "Device ID (default: the default render device)")
	flag.Float64Var(&tone, "tone", 0, "Play a sine tone of this frequency instead of a file")
	flag.Float64Var(&seconds, "seconds", 2, "Tone duration in seconds")
	flag.DurationVar(&buffer, "buffer", 0, "Buffer duration (default 50ms)")
	flag.BoolVar(&exclusive, "exclusive", false, "Open the device in exclusive mode")
	flag.Parse()

	var (
		c    wasapi.Config
		data []byte
		err  error
	)

	if tone > 0 {
		c = wasapi.Config{Rate: 48000, Channels: 2, Format: wasapi.F32}
		data = sine(c, tone, seconds)
	} else {
		if flag.NArg() != 1 {
			fmt.Fprintln(os.Stderr, "usage: play [flags] file.wav | play -tone 440")
			os.Exit(2)
		}

		c, data, err = readWAV(flag.Arg(0))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}

	c.Buffer = buffer
	c.Exclusive = exclusive

	s, err := wasapi.OpenPlayback(device, c)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer s.Close()

	fmt.Printf("playing %d Hz, %d channels, %s, buffer %d frames\n", c.Rate, c.Channels, c.Format, s.BufferFrames())

	if _, err := s.Write(data); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if err := s.Drain(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func sine(c wasapi.Config, freq, seconds float64) []byte {
	n := int(seconds * float64(c.Rate))
	b := make([]byte, 0, n*c.FrameSize())

	for i := range n {
		v := float32(0.2 * math.Sin(2*math.Pi*freq*float64(i)/float64(c.Rate)))
		for range c.Channels {
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
		}
	}

	return b
}

func readWAV(path string) (wasapi.Config, []byte, error) {
	var c wasapi.Config

	b, err := os.ReadFile(path)
	if err != nil {
		return c, nil, err
	}

	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return c, nil, errors.New("not a WAV file")
	}

	var (
		tag, bits int
		data      []byte
	)

	for p := b[12:]; len(p) >= 8; {
		id, size := string(p[:4]), int(binary.LittleEndian.Uint32(p[4:]))
		p = p[8:]

		if size > len(p) {
			size = len(p)
		}

		switch id {
		case "fmt ":
			if size < 16 {
				return c, nil, io.ErrUnexpectedEOF
			}

			tag = int(binary.LittleEndian.Uint16(p))
			c.Channels = int(binary.LittleEndian.Uint16(p[2:]))
			c.Rate = int(binary.LittleEndian.Uint32(p[4:]))
			bits = int(binary.LittleEndian.Uint16(p[14:]))

			if tag == 0xFFFE && size >= 26 {
				tag = int(binary.LittleEndian.Uint16(p[24:]))
			}
		case "data":
			data = p[:size]
		}

		p = p[min(len(p), size+size&1):]
	}

	switch {
	case tag == 3 && bits == 32:
		c.Format = wasapi.F32
	case tag == 1 && bits == 16:
		c.Format = wasapi.S16
	case tag == 1 && bits == 24:
		c.Format = wasapi.S24
	case tag == 1 && bits == 32:
		c.Format = wasapi.S32
	default:
		return c, nil, fmt.Errorf("unsupported WAV format tag %d, %d bits", tag, bits)
	}

	return c, data, nil
}
