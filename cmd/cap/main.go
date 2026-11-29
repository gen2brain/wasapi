//go:build windows

package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/gen2brain/wasapi"
)

func main() {
	var (
		device   string
		loopback bool
		rate     int
		channels int
		duration time.Duration
	)

	flag.StringVar(&device, "device", "", "Device ID (default: the default capture device, or render device with -loopback)")
	flag.BoolVar(&loopback, "loopback", false, "Capture what a render device plays")
	flag.IntVar(&rate, "rate", 48000, "Sample rate in Hz")
	flag.IntVar(&channels, "channels", 2, "Number of channels")
	flag.DurationVar(&duration, "duration", 5*time.Second, "Capture duration")
	flag.Parse()

	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: cap [flags] out.wav")
		os.Exit(2)
	}

	c := wasapi.Config{Rate: rate, Channels: channels, Format: wasapi.S16}

	open := wasapi.OpenCapture
	if loopback {
		open = wasapi.OpenLoopback
	}

	s, err := open(device, c)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer s.Close()

	data := make([]byte, int(duration.Seconds()*float64(rate))*c.FrameSize())

	if _, err := s.Read(data); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	h := make([]byte, 0, 44)
	h = append(h, "RIFF"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(36+len(data)))
	h = append(h, "WAVEfmt "...)
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint16(h, uint16(channels))
	h = binary.LittleEndian.AppendUint32(h, uint32(rate))
	h = binary.LittleEndian.AppendUint32(h, uint32(rate*c.FrameSize()))
	h = binary.LittleEndian.AppendUint16(h, uint16(c.FrameSize()))
	h = binary.LittleEndian.AppendUint16(h, 16)
	h = append(h, "data"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(data)))

	if err := os.WriteFile(flag.Arg(0), append(h, data...), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Printf("captured %v, %d discontinuities\n", duration, s.Discontinuities())
}
